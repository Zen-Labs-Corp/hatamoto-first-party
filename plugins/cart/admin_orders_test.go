package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// adminFetch answers http.fetch for the shop of adminShop; a test may swap it.
var adminFetch func(map[string]any) (string, error)

// adminShop opens a Postgres test schema and puts a shop on top of it: Stripe
// keys in the settings, fetch answering http.fetch (a call fails when it is
// nil) and the site origin for links. fetches records every http.fetch call.
func adminShop(t *testing.T, fetch func(map[string]any) (string, error)) (*pgEnvT, *[]map[string]any) {
	t.Helper()
	e := openPG(t)
	var fetches []map[string]any
	adminFetch = fetch
	t.Cleanup(func() { adminFetch = nil })
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		switch fn {
		case sdk.FnSettingsGet:
			return json.Unmarshal([]byte(mailSettings), out)
		case sdk.FnEntitiesGet:
			return json.Unmarshal([]byte(`{"url":"https://shop.example/checkout"}`), out)
		case sdk.FnHTTPFetch:
			fetches = append(fetches, a)
			if adminFetch == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := adminFetch(a)
			if err != nil {
				return err
			}
			return json.Unmarshal([]byte(cell), out)
		}
		return inner(fn, args, out)
	}
	return e, &fetches
}

// seedOrd describes an order to insert. Zero values: a paid delivery order of
// 2 x 1000 plus 495 shipping.
type seedOrd struct {
	Status, Hold, Method string
	Paid                 int64 // paid_amount; -1 = never paid
	Refunded             int64
	AddressCheck         bool
	Email                string
	Note                 string
	Lines                []seedLine
}

type seedLine struct {
	Product, Variant string
	Qty              int
	Tracked          bool
	Restocked        int
}

// seedOrder inserts an order and its lines and returns its id and token.
func seedOrder(t *testing.T, e *pgEnvT, o seedOrd) (int64, string) {
	t.Helper()
	if o.Status == "" {
		o.Status = "paid"
	}
	if o.Hold == "" {
		o.Hold = "sold"
	}
	if o.Method == "" {
		o.Method = "delivery"
	}
	if o.Paid == 0 {
		o.Paid = 2495
	}
	if o.Email == "" {
		o.Email = "buyer@example.com"
	}
	if o.Lines == nil {
		o.Lines = []seedLine{{"p1", "", 2, true, 0}}
	}
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	pending := o.Status == "pending" || o.Status == "expired"
	var paid any
	if o.Paid >= 0 && !pending {
		paid = o.Paid
	}
	rate, pickup := "Standard", `{}`
	if o.Method == "collection" {
		rate, pickup = "", `{"name":"Test Shop","address":"1 Test Street"}`
	}
	seed(t, e, `INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, rate_name, pickup, region, address_check, currency,
  items_total, shipping_total, total, paid_amount, refunded_amount, payment_intent, stripe_session_id, email, name, note, number, paid_at, shipped_at,
  created_at, updated_at)
  VALUES ($1, $1, $2, $3, now() + interval '30 minutes', $4, $5, $6::jsonb, 'GB-EDH', $7, 'GBP', 2000, 495, 2495, $8, $9, $10, $11, $12, 'Test Customer', $13,
    CASE WHEN $2 IN ('pending', 'expired') THEN NULL ELSE nextval('order_no') END, CASE WHEN $2 IN ('pending', 'expired') THEN NULL ELSE now() END,
    CASE WHEN $2 = 'shipped' THEN now() END, now(), now())`,
		tok, o.Status, o.Hold, o.Method, rate, pickup, o.AddressCheck, paid, o.Refunded, "pi_test_"+tok[:8], "cs_test_"+tok[:8], o.Email, o.Note)
	id := count(t, e, `SELECT id FROM orders WHERE token = $1`, tok)
	for i, l := range o.Lines {
		seed(t, e, `INSERT INTO order_lines (order_id, pos, product_id, variant_key, name, sku, unit_amount, qty, tracked, restocked)
  VALUES ($1, $2, $3, $4, $3, 'SKU-' || $3, 1000, $5, $6, $7)`, id, i+1, l.Product, l.Variant, l.Qty, l.Tracked, l.Restocked)
	}
	return id, tok
}

// adminCall runs an /admin request as role and decodes the JSON answer.
func adminCall(t *testing.T, method, pattern, role string, id int64, query map[string]string, body string) (int, map[string]any, string) {
	t.Helper()
	r := adminRequest(method, pattern, role)
	r.Body = body
	if id != 0 {
		r.PathValues = map[string]string{"id": strconv.FormatInt(id, 10)}
		r.Path = strings.Replace(pattern, "{id}", strconv.FormatInt(id, 10), 1)
	}
	if len(query) > 0 {
		r.Query = map[string][]string{}
		for k, v := range query {
			r.Query[k] = []string{v}
		}
	}
	resp, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &m)
	return resp.Status, m, resp.Body
}

func rowIDs(m map[string]any) []int64 {
	var ids []int64
	for _, r := range m["rows"].([]any) {
		ids = append(ids, int64(r.(map[string]any)["id"].(float64)))
	}
	return ids
}

func sameIDs(got []int64, want ...int64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestAdminOrdersTabsAndCounts(t *testing.T) {
	e, _ := adminShop(t, nil)
	plain, _ := seedOrder(t, e, seedOrd{})
	checked, _ := seedOrder(t, e, seedOrd{AddressCheck: true})
	collect, _ := seedOrder(t, e, seedOrd{Method: "collection"})
	shipped, _ := seedOrder(t, e, seedOrd{Status: "shipped"})
	held, _ := seedOrder(t, e, seedOrd{Status: "pending", Hold: "held"})
	expired, _ := seedOrder(t, e, seedOrd{Status: "expired", Hold: "released"})
	seed(t, e, `INSERT INTO withdrawals (order_id, requested_at, reason, lines) VALUES ($1, now(), 'changed my mind', '[{"pos":1,"qty":1}]')`, plain)

	// To pack: the order with an address to check first.
	code, m, body := adminCall(t, "GET", "/admin/orders", "editor", 0, map[string]string{"tab": "to_pack"}, "")
	if code != 200 || !sameIDs(rowIDs(m), checked, plain) {
		t.Fatalf("to_pack = %d %s", code, body)
	}
	counts := m["counts"].(map[string]any)
	if counts["to_pack"] != 2.0 || counts["to_collect"] != 1.0 || counts["withdrawals"] != 1.0 {
		t.Errorf("counts = %v", counts)
	}
	first := m["rows"].([]any)[0].(map[string]any)
	if first["address_check"] != true || first["region"] != "GB-EDH" || first["ref"] != "HL-1002" || first["status"] != "paid" {
		t.Errorf("row = %v", first)
	}
	// Nothing in a list row can identify a payment or a link.
	for _, k := range []string{"token", "stripe_session_id", "stripe_session_url", "cart_id", "payment_intent"} {
		if strings.Contains(body, k) || strings.Contains(body, "pi_test_") || strings.Contains(body, "cs_test_") {
			t.Errorf("list row holds %s", k)
		}
	}

	_, m, _ = adminCall(t, "GET", "/admin/orders", "owner", 0, map[string]string{"tab": "to_collect"}, "")
	if !sameIDs(rowIDs(m), collect) || m["rows"].([]any)[0].(map[string]any)["rate_name"] != "Test Shop" {
		t.Errorf("to_collect = %v", m)
	}
	_, m, _ = adminCall(t, "GET", "/admin/orders", "owner", 0, map[string]string{"tab": "shipped"}, "")
	if !sameIDs(rowIDs(m), shipped) {
		t.Errorf("shipped = %v", m)
	}
	// All: numbered orders and the held checkout, newest first; not the expired one.
	_, m, _ = adminCall(t, "GET", "/admin/orders", "owner", 0, map[string]string{"tab": "all"}, "")
	if !sameIDs(rowIDs(m), held, shipped, collect, checked, plain) {
		t.Errorf("all = %v, want the held checkout and no expired one (%d)", rowIDs(m), expired)
	}
	if held := m["rows"].([]any)[0].(map[string]any); held["ref"] != "" || held["status"] != "pending" {
		t.Errorf("held row = %v", held)
	}
	// Withdrawals tab joins the order.
	_, m, _ = adminCall(t, "GET", "/admin/orders", "editor", 0, map[string]string{"tab": "withdrawals"}, "")
	rows := m["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["withdrawal"].(map[string]any)["reason"] != "changed my mind" || rows[0].(map[string]any)["id"] != float64(plain) {
		t.Errorf("withdrawals = %v", m)
	}
	// The stored [{"pos","qty"}] comes back with the order line's name.
	if got := rows[0].(map[string]any)["withdrawal"].(map[string]any)["lines"].([]any); len(got) != 1 ||
		got[0].(map[string]any)["pos"] != 1.0 || got[0].(map[string]any)["qty"] != 1.0 || got[0].(map[string]any)["name"] == "" {
		t.Errorf("withdrawn lines = %v", got)
	}
}

func TestAdminOrdersPagingAndBadInput(t *testing.T) {
	e, _ := adminShop(t, nil)
	var ids []int64
	for range 52 {
		id, _ := seedOrder(t, e, seedOrd{})
		ids = append(ids, id)
	}
	_, m, _ := adminCall(t, "GET", "/admin/orders", "owner", 0, map[string]string{"tab": "all"}, "")
	if len(rowIDs(m)) != 50 || m["next"] != float64(ids[2]) {
		t.Fatalf("page 1 = %d rows, next %v, want 50 rows, next %d", len(rowIDs(m)), m["next"], ids[2])
	}
	_, m, _ = adminCall(t, "GET", "/admin/orders", "owner", 0, map[string]string{"tab": "all", "before": strconv.FormatInt(ids[2], 10)}, "")
	if !sameIDs(rowIDs(m), ids[1], ids[0]) || m["next"] != 0.0 {
		t.Errorf("page 2 = %v next %v", rowIDs(m), m["next"])
	}
	for _, q := range []map[string]string{{"tab": "nope"}, {"tab": "all", "before": "x"}, {"tab": "all", "before": "-3"}} {
		if code, _, _ := adminCall(t, "GET", "/admin/orders", "owner", 0, q, ""); code != 400 {
			t.Errorf("%v = %d, want 400", q, code)
		}
	}
}

func TestAdminOrderDetail(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, tok := seedOrder(t, e, seedOrd{AddressCheck: true, Refunded: 500, Note: "Gift wrap", Lines: []seedLine{{"p1", "", 2, true, 1}, {"p2", "red", 1, false, 0}}})
	seed(t, e, `INSERT INTO withdrawals (order_id, requested_at, lines) VALUES ($1, now(), '[{"pos":2,"qty":1}]')`, id)
	code, m, body := adminCall(t, "GET", "/admin/orders/{id}", "owner", id, nil, "")
	if code != 200 || m["ok"] != true {
		t.Fatalf("detail = %d %s", code, body)
	}
	if m["ref"] != "HL-1001" || m["refunded_amount"] != 500.0 || m["paid_amount"] != 2495.0 || m["region"] != "GB-EDH" ||
		m["address_check"] != true || m["note"] != "Gift wrap" || m["can_refund"] != true || m["can_cancel"] != true {
		t.Errorf("detail = %v", m)
	}
	lines := m["lines"].([]any)
	if len(lines) != 2 || lines[0].(map[string]any)["restocked"] != 1.0 || lines[0].(map[string]any)["tracked"] != true || lines[1].(map[string]any)["tracked"] != false {
		t.Errorf("lines = %v", lines)
	}
	if ws := m["withdrawals"].([]any); len(ws) != 1 {
		t.Errorf("withdrawals = %v", ws)
	} else if wl := ws[0].(map[string]any)["lines"].([]any); len(wl) != 1 || wl[0].(map[string]any)["pos"] != 2.0 ||
		wl[0].(map[string]any)["qty"] != 1.0 || wl[0].(map[string]any)["name"] != lines[1].(map[string]any)["name"] {
		t.Errorf("withdrawn lines = %v", wl)
	}
	for _, secret := range []string{tok, "pi_test_", "cs_test_", "payment_intent", "stripe_session", "cart_id", "token"} {
		if strings.Contains(body, secret) {
			t.Errorf("detail holds %q", secret)
		}
	}
	for _, key := range []string{"giftcard_total", "giftcard_last4", "card_refundable", "stripe_refundable", "sold_cards"} {
		if _, ok := m[key]; !ok {
			t.Errorf("detail lacks %q", key)
		}
	}
	if m["giftcard_total"] != 0.0 || m["stripe_refundable"] != 1995.0 || m["card_refundable"] != 0.0 || len(m["sold_cards"].([]any)) != 0 {
		t.Errorf("gift card keys of an order without a card = %v", m)
	}
	// An editor sees the order but cannot refund or cancel.
	_, m, _ = adminCall(t, "GET", "/admin/orders/{id}", "editor", id, nil, "")
	if m["can_refund"] != false || m["can_cancel"] != false {
		t.Errorf("editor can_refund = %v can_cancel = %v", m["can_refund"], m["can_cancel"])
	}
	if code, _, _ := adminCall(t, "GET", "/admin/orders/{id}", "owner", 999999, nil, ""); code != 404 {
		t.Errorf("unknown id = %d, want 404", code)
	}
}

func TestAdminOrdersStatementsPassGuardWords(t *testing.T) {
	for _, s := range []string{sqlTabToPack, sqlTabToCollect, sqlTabShipped, sqlTabPartly, sqlTabAll, sqlTabWithdrawals, sqlAdminOrder} {
		assertGuardWords(t, s)
	}
}

func mailKinds(t *testing.T, e *pgEnvT, id int64) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1`, id)
}

func TestAdminShip(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	pickup, _ := seedOrder(t, e, seedOrd{Method: "collection"})

	for _, body := range []string{`{"tracking_url":"javascript:x"}`, `{"tracking_url":"https://track.example/` + strings.Repeat("a", 500) + `"}`, `{"tracking":"x"}`, `{"tracking_url":"https://track.example"} {}`} {
		if code, _, _ := adminCall(t, "POST", "/admin/orders/{id}/ship", "editor", id, nil, body); code != 400 {
			t.Errorf("ship %.60q = %d, want 400", body, code)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE status = 'shipped'`); n != 0 || mailKinds(t, e, id) != 0 {
		t.Fatalf("a refused ship changed something (%d shipped)", n)
	}
	code, m, body := adminCall(t, "POST", "/admin/orders/{id}/ship", "editor", id, nil, `{"tracking_url":" https://track.example/t/1 "}`)
	if code != 200 || m["status"] != "shipped" {
		t.Fatalf("ship = %d %s", code, body)
	}
	if count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'shipped' AND shipped_at IS NOT NULL AND tracking_url = 'https://track.example/t/1'`, id) != 1 ||
		count(t, e, `SELECT count(*) FROM mail_queue WHERE dedupe ~ ('^order_shipped:' || $1::bigint::text || ':[0-9]+$') AND kind = 'order_shipped'`, id) != 1 {
		t.Error("the order is not shipped with its link and one mail")
	}
	// Twice, and a collection order: 409, still one mail.
	if code, _, _ := adminCall(t, "POST", "/admin/orders/{id}/ship", "owner", id, nil, `{}`); code != 409 {
		t.Errorf("second ship = %d, want 409", code)
	}
	if code, _, _ := adminCall(t, "POST", "/admin/orders/{id}/ship", "owner", pickup, nil, `{}`); code != 409 {
		t.Errorf("ship a collection order = %d, want 409", code)
	}
	if mailKinds(t, e, id) != 1 || mailKinds(t, e, pickup) != 0 {
		t.Error("a refused ship queued a mail")
	}
	// A shipped order cannot be un-shipped by ready or collected either.
	if code, _, _ := adminCall(t, "POST", "/admin/orders/{id}/collected", "owner", id, nil, ""); code != 409 {
		t.Errorf("collected on a delivery order = %d, want 409", code)
	}
	if code, _, _ := adminCall(t, "POST", "/admin/orders/{id}/ship", "owner", 987654, nil, `{}`); code != 409 {
		t.Errorf("unknown order = %d, want 409", code)
	}
	assertGuardWords(t, shipPartsSQL)
	assertGuardWords(t, readySQL)
}

func TestAdminReadyAndCollected(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{Method: "collection"})
	short, _ := seedOrder(t, e, seedOrd{Method: "collection", Status: "paid_short", Hold: "none"})
	post := func(step string, id int64, body string) (int, map[string]any) {
		code, m, _ := adminCall(t, "POST", "/admin/orders/{id}/"+step, "editor", id, nil, body)
		return code, m
	}
	if code, _ := post("collected", id, `{"x":1}`); code != 400 {
		t.Errorf("unknown key = %d, want 400", code)
	}
	if code, m := post("ready", id, ""); code != 200 || m["status"] != "ready" {
		t.Fatalf("ready = %d %v", code, m)
	}
	if code, _ := post("ready", id, "{}"); code != 409 {
		t.Errorf("ready twice = %d, want 409", code)
	}
	if code, m := post("collected", id, "{}"); code != 200 || m["status"] != "collected" {
		t.Fatalf("collected = %d %v", code, m)
	}
	if code, _ := post("ready", id, "{}"); code != 409 {
		t.Errorf("ready after collected = %d, want 409", code)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind IN ('order_ready', 'order_collected')`, id); n != 2 {
		t.Errorf("%d mails, want order_ready and order_collected", n)
	}
	if count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND ready_at IS NOT NULL AND collected_at IS NOT NULL`, id) != 1 {
		t.Error("ready_at and collected_at are not both set")
	}
	// A paid_short order may be collected straight away.
	if code, _ := post("collected", short, "{}"); code != 200 {
		t.Errorf("collect a paid_short order = %d, want 200", code)
	}
	// Stock is never touched by a step.
	if count(t, e, `SELECT count(*) FROM stock`) != 0 {
		t.Error("a step wrote stock")
	}
	assertGuardWords(t, readySQL)
	assertGuardWords(t, collectedSQL)
}

// shipPost ships through the route and returns the status code and answer.
func shipPost(t *testing.T, id int64, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/orders/{id}/ship", "editor", id, nil, body)
	return code, m
}

// Two parcels: the order is partly_shipped with no shipped_at until the last
// unit is out, each parcel has its own mail row and its own event.
func TestPGShipPartsTwoParcels(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, true, 0}}})

	if code, m := shipPost(t, id, `{"tracking_url":"https://track.example/a","lines":[{"pos":1,"qty":2}]}`); code != 200 || m["status"] != "partly_shipped" {
		t.Fatalf("first parcel = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'partly_shipped' AND shipped_at IS NULL AND tracking_url = 'https://track.example/a'`, id); n != 1 {
		t.Error("after parcel 1 the order is not partly_shipped with no shipped_at")
	}
	if code, m := shipPost(t, id, `{"lines":[{"pos":2,"qty":1}]}`); code != 200 || m["status"] != "shipped" {
		t.Fatalf("second parcel = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'shipped' AND shipped_at IS NOT NULL AND tracking_url = 'https://track.example/a'`, id); n != 1 {
		t.Error("after parcel 2 the order is not shipped with shipped_at")
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments WHERE order_id = $1`, id); n != 2 {
		t.Errorf("fulfilments = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(DISTINCT dedupe) FROM mail_queue WHERE order_id = $1 AND kind = 'order_shipped'`, id); n != 2 {
		t.Errorf("order_shipped mails = %d, want 2 with distinct dedupe keys", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'status' AND actor <> '' AND text LIKE '%shipped parcel %'`, id); n != 2 {
		t.Errorf("ship events = %d, want 2", n)
	}
	// Nothing is left: a third ship is refused.
	if code, _ := shipPost(t, id, `{}`); code != 409 {
		t.Errorf("ship of a shipped order = %d, want 409", code)
	}
}

// A request over what is left, a unit that was refunded back, an unknown line
// and a parcel with nothing in it are refused with 409 and change nothing.
func TestPGShipNeverOverships(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 3, true, 1}}})
	before := snapshot(t, e)
	for _, body := range []string{
		`{"lines":[{"pos":1,"qty":3}]}`, // 3 sold, 1 restocked: only 2 can go
		`{"lines":[{"pos":9,"qty":1}]}`,
	} {
		if code, _ := shipPost(t, id, body); code != 409 {
			t.Errorf("ship %s = %d, want 409", body, code)
		}
	}
	if snapshot(t, e) != before || count(t, e, `SELECT count(*) FROM fulfilments`) != 0 {
		t.Fatal("a refused ship changed something")
	}
	if code, _ := shipPost(t, id, `{"lines":[{"pos":1,"qty":1}]}`); code != 200 {
		t.Fatalf("ship 1 of 2 = %d", code)
	}
	if code, _ := shipPost(t, id, `{"lines":[{"pos":1,"qty":2}]}`); code != 409 {
		t.Errorf("ship 2 with 1 left = %d, want 409", code)
	}
	if code, m := shipPost(t, id, `{}`); code != 200 || m["status"] != "shipped" {
		t.Errorf("ship the rest = %d %v", code, m)
	}
	// Bad bodies never reach the database.
	for _, body := range []string{`{"lines":[{"pos":1,"qty":0}]}`, `{"lines":[{"pos":1,"qty":1},{"pos":1,"qty":1}]}`, `{"lines":[{"pos":0,"qty":1}]}`} {
		if code, _ := shipPost(t, id, body); code != 400 {
			t.Errorf("ship %s = %d, want 400", body, code)
		}
	}
}

// Two ships of the same order at once: one parcel, one winner.
func TestPGShipConcurrent(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	codes := make(chan int, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := shipPost(t, id, `{}`)
			codes <- code
		}()
	}
	wg.Wait()
	close(codes)
	wins := 0
	for c := range codes {
		if c == 200 {
			wins++
		} else if c != 409 {
			t.Errorf("a ship answered %d", c)
		}
	}
	if wins != 1 {
		t.Errorf("%d ships won, want 1", wins)
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments WHERE order_id = $1`, id); n != 1 {
		t.Errorf("fulfilments = %d, want 1", n)
	}
}

func TestTrackingURLHTTPSOnly(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	for _, link := range []string{"http://track.example/t/1", "https://user:pw@track.example/t/1", "https://user@track.example/t/1"} {
		if code, _ := shipPost(t, id, `{"tracking_url":"`+link+`"}`); code != 400 {
			t.Errorf("tracking %q = %d, want 400", link, code)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments`); n != 0 {
		t.Fatal("a refused link shipped the order")
	}
	if code, _ := shipPost(t, id, `{"tracking_url":"https://track.example/t/1"}`); code != 200 {
		t.Errorf("an https link = %d, want 200", code)
	}
}

// The mail of a parcel lists that parcel's lines and link only.
func TestShippedMailListsParcelLines(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, true, 0}}})
	if code, _ := shipPost(t, id, `{"tracking_url":"https://track.example/one","lines":[{"pos":1,"qty":1}]}`); code != 200 {
		t.Fatal("parcel 1")
	}
	if code, _ := shipPost(t, id, `{"tracking_url":"https://track.example/two","lines":[{"pos":2,"qty":1}]}`); code != 200 {
		t.Fatal("parcel 2")
	}
	for _, c := range []struct{ detail, want, not, link, notLink string }{
		{"1", "p1: \u00d7 1", "p2", "https://track.example/one", "https://track.example/two"},
		{"2", "p2: \u00d7 1", "p1", "https://track.example/two", "https://track.example/one"},
	} {
		fid := count(t, e, `SELECT id FROM fulfilments WHERE order_id = $1 ORDER BY id OFFSET $2 LIMIT 1`, id, map[string]int{"1": 0, "2": 1}[c.detail])
		m, ok, err := compose(mailOrderShipped, id, strconv.FormatInt(fid, 10))
		if err != nil || !ok {
			t.Fatalf("compose parcel %s = %v %v", c.detail, ok, err)
		}
		if !strings.Contains(m.Text, c.want) || strings.Contains(m.Text, c.not) || !strings.Contains(m.Text, c.link) || strings.Contains(m.Text, c.notLink) {
			t.Errorf("parcel %s mail:\n%s", c.detail, m.Text)
		}
	}
	// A mail queued by 0.1 has no parcel in its key: it speaks of the order.
	if m, ok, err := compose(mailOrderShipped, id, ""); err != nil || !ok || !strings.Contains(m.Text, "has left the shop") {
		t.Errorf("whole-order mail = %v %v %q", ok, err, m.Text)
	}
}

// search runs the All tab with filters as role owner.
func search(t *testing.T, q map[string]string) []int64 {
	t.Helper()
	q["tab"] = "all"
	code, m, body := adminCall(t, "GET", "/admin/orders", "editor", 0, q, "")
	if code != 200 {
		t.Fatalf("search %v = %d %s", q, code, body)
	}
	return rowIDs(m)
}

func TestPGSearchNumberExact(t *testing.T) {
	e, _ := adminShop(t, nil)
	a, _ := seedOrder(t, e, seedOrd{})
	b, _ := seedOrder(t, e, seedOrd{})
	na := count(t, e, `SELECT number FROM orders WHERE id = $1`, a)
	for _, q := range []string{strconv.FormatInt(na, 10), "HL-" + strconv.FormatInt(na, 10), "hl-" + strconv.FormatInt(na, 10)} {
		if got := search(t, map[string]string{"q": q}); !sameIDs(got, a) {
			t.Errorf("q=%q = %v, want only %d (not %d)", q, got, a, b)
		}
	}
	if got := search(t, map[string]string{"q": "999999"}); len(got) != 0 {
		t.Errorf("unknown number = %v", got)
	}
}

func TestPGSearchEmailPrefixCaseless(t *testing.T) {
	e, _ := adminShop(t, nil)
	a, _ := seedOrder(t, e, seedOrd{Email: "Alice.Smith@example.com"})
	b, _ := seedOrder(t, e, seedOrd{Email: "bob@example.org"})
	seed(t, e, `UPDATE orders SET name = 'Carol Jones' WHERE id = $1`, b)
	if got := search(t, map[string]string{"q": "ALICE.sm"}); !sameIDs(got, a) {
		t.Errorf("email prefix = %v, want %d", got, a)
	}
	if got := search(t, map[string]string{"q": "carol"}); !sameIDs(got, b) {
		t.Errorf("name prefix = %v, want %d", got, b)
	}
	if got := search(t, map[string]string{"q": "smith"}); len(got) != 0 {
		t.Errorf("a prefix search matched the middle: %v", got)
	}
}

func TestPGSearchLikeEscapes(t *testing.T) {
	e, _ := adminShop(t, nil)
	seedOrder(t, e, seedOrd{Email: "a@example.com"})
	pct, _ := seedOrder(t, e, seedOrd{Email: "100%off@example.com"})
	if got := search(t, map[string]string{"q": "%"}); len(got) != 0 {
		t.Errorf("%% matched everything: %v", got)
	}
	if got := search(t, map[string]string{"q": "_"}); len(got) != 0 {
		t.Errorf("_ matched everything: %v", got)
	}
	if got := search(t, map[string]string{"q": "100%o"}); !sameIDs(got, pct) {
		t.Errorf("literal percent = %v, want %d", got, pct)
	}
}

func TestPGFilterDateStatusTag(t *testing.T) {
	e, _ := adminShop(t, nil)
	old, _ := seedOrder(t, e, seedOrd{})
	mid, _ := seedOrder(t, e, seedOrd{Status: "shipped"})
	newest, _ := seedOrder(t, e, seedOrd{})
	seed(t, e, `UPDATE orders SET created_at = '2026-01-10T23:30:00Z' WHERE id = $1`, old)
	seed(t, e, `UPDATE orders SET created_at = '2026-02-01T00:00:00Z', tags = '["gift","vip"]' WHERE id = $1`, mid)
	seed(t, e, `UPDATE orders SET created_at = '2026-03-05T12:00:00Z', tags = '["gift"]' WHERE id = $1`, newest)
	cases := []struct {
		q    map[string]string
		want []int64
	}{
		{map[string]string{"from": "2026-02-01"}, []int64{newest, mid}},
		{map[string]string{"to": "2026-01-10"}, []int64{old}}, // inclusive of the whole day
		{map[string]string{"from": "2026-01-11", "to": "2026-02-01"}, []int64{mid}},
		{map[string]string{"status": "shipped"}, []int64{mid}},
		{map[string]string{"tag": "gift"}, []int64{newest, mid}},
		{map[string]string{"tag": "vip", "status": "shipped"}, []int64{mid}},
		{map[string]string{"tag": "vip", "status": "paid"}, nil},
	}
	for _, c := range cases {
		if got := search(t, c.q); !sameIDs(got, c.want...) {
			t.Errorf("%v = %v, want %v", c.q, got, c.want)
		}
	}
	// A filter keeps the paging cursor.
	if got := search(t, map[string]string{"tag": "gift", "before": strconv.FormatInt(newest, 10)}); !sameIDs(got, mid) {
		t.Errorf("filtered page = %v", got)
	}
}

func TestSearchBadFiltersAre400(t *testing.T) {
	// The request is refused before any query.
	h := newFakeHost(t)
	for _, q := range []map[string]string{
		{"tab": "all", "from": "01/02/2026"}, {"tab": "all", "to": "2026-13-01"}, {"tab": "all", "status": "nope"},
		{"tab": "all", "q": strings.Repeat("a", 101)}, {"tab": "all", "tag": strings.Repeat("a", 31)},
		{"tab": "to_pack", "q": "x"}, {"tab": "shipped", "status": "paid"},
	} {
		if code, _, _ := adminCall(t, "GET", "/admin/orders", "owner", 0, q, ""); code != 400 {
			t.Errorf("%v = %d, want 400", q, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused search ran %d queries", len(h.calls))
	}
}

func TestSearchCodeFilterBad400(t *testing.T) {
	// The request is refused before any query: a code outside its alphabet, too long, or off the All tab.
	h := newFakeHost(t)
	for _, q := range []map[string]string{
		{"tab": "all", "code": "SAVE 10"}, {"tab": "all", "code": "SAVE%"}, {"tab": "all", "code": strings.Repeat("A", 33)},
		{"tab": "to_pack", "code": "SAVE10"},
	} {
		if code, _, _ := adminCall(t, "GET", "/admin/orders", "owner", 0, q, ""); code != 400 {
			t.Errorf("%v = %d, want 400", q, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused search ran %d queries", len(h.calls))
	}
}

func TestPGFilterDiscountCode(t *testing.T) {
	e, _ := adminShop(t, nil)
	spring, _ := seedOrder(t, e, seedOrd{})
	other, _ := seedOrder(t, e, seedOrd{})
	plain, _ := seedOrder(t, e, seedOrd{})
	seed(t, e, `UPDATE orders SET discount_code = 'SPRING10', discount_total = 100 WHERE id = $1`, spring)
	seed(t, e, `UPDATE orders SET discount_code = 'SPRING100' WHERE id = $1`, other)
	cases := []struct {
		q    map[string]string
		want []int64
	}{
		{map[string]string{"code": "spring10"}, []int64{spring}}, // case-folded, exact
		{map[string]string{"code": "SPRING10"}, []int64{spring}},
		{map[string]string{"code": "SPRING"}, nil},
		{map[string]string{"code": "spring10", "status": "paid"}, []int64{spring}},
		{map[string]string{"status": "paid"}, []int64{plain, other, spring}},
	}
	for _, c := range cases {
		if got := search(t, c.q); !sameIDs(got, c.want...) {
			t.Errorf("%v = %v, want %v", c.q, got, c.want)
		}
	}
}

func TestPGPartlyShippedTabCount(t *testing.T) {
	e, _ := adminShop(t, nil)
	part, _ := seedOrder(t, e, seedOrd{Status: "partly_shipped"})
	seedOrder(t, e, seedOrd{Status: "shipped"})
	seedOrder(t, e, seedOrd{})
	code, m, body := adminCall(t, "GET", "/admin/orders", "editor", 0, map[string]string{"tab": "partly_shipped"}, "")
	if code != 200 || !sameIDs(rowIDs(m), part) {
		t.Fatalf("partly_shipped = %d %s", code, body)
	}
	if c := m["counts"].(map[string]any); c["partly_shipped"] != 1.0 || c["to_pack"] != 1.0 {
		t.Errorf("counts = %v", c)
	}
}

func TestPGDetailHasEventsFulfilmentsTags(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 3, true, 0}, {"p2", "", 1, true, 0}}})
	seed(t, e, `UPDATE orders SET tags = '["gift"]' WHERE id = $1`, id)
	if code, m := shipPost(t, id, `{"lines":[{"pos":1,"qty":2}]}`); code != 200 || m["status"] != "partly_shipped" {
		t.Fatalf("ship = %d %v", code, m)
	}
	seed(t, e, `INSERT INTO order_events (order_id, at, actor, kind, text) VALUES ($1, now() - interval '1 hour', 'u1', 'note', 'call first')`, id)
	code, m, body := adminCall(t, "GET", "/admin/orders/{id}", "editor", id, nil, "")
	if code != 200 {
		t.Fatalf("detail = %d %s", code, body)
	}
	if tags := m["tags"].([]any); len(tags) != 1 || tags[0] != "gift" {
		t.Errorf("tags = %v", tags)
	}
	fs := m["fulfilments"].([]any)
	if len(fs) != 1 || fs[0].(map[string]any)["actor"] != "u1" || len(fs[0].(map[string]any)["lines"].([]any)) != 1 {
		t.Errorf("fulfilments = %v", fs)
	}
	lines := m["lines"].([]any)
	if l := lines[0].(map[string]any); l["shipped"] != 2.0 || l["left"] != 1.0 {
		t.Errorf("line 1 = %v", l)
	}
	if l := lines[1].(map[string]any); l["shipped"] != 0.0 || l["left"] != 1.0 {
		t.Errorf("line 2 = %v", l)
	}
	evs := m["events"].([]any)
	if len(evs) != 2 || evs[0].(map[string]any)["kind"] != "status" || evs[1].(map[string]any)["text"] != "call first" {
		t.Errorf("events = %v (newest first)", evs)
	}
	// The parcel list never carries what identifies a payment.
	for _, secret := range []string{"pi_test_", "cs_test_", "token"} {
		if strings.Contains(body, secret) {
			t.Errorf("detail holds %q", secret)
		}
	}
}

func TestSearchEditorRowsNoContactExtras(t *testing.T) {
	e, _ := adminShop(t, nil)
	seedOrder(t, e, seedOrd{})
	_, m, _ := adminCall(t, "GET", "/admin/orders", "editor", 0, map[string]string{"tab": "all"}, "")
	row := m["rows"].([]any)[0].(map[string]any)
	for _, k := range []string{"phone", "ship_line1", "ship_name", "ship_city", "ship_postal_code", "note", "tracking_url"} {
		if _, has := row[k]; has {
			t.Errorf("list row has %s", k)
		}
	}
	if tags, ok := row["tags"].([]any); !ok || len(tags) != 0 {
		t.Errorf("tags = %v, want []", row["tags"])
	}
}

func notePost(t *testing.T, role string, id int64, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/orders/{id}/note", role, id, nil, body)
	return code, m
}

func TestPGNoteAdded(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	if code, m := notePost(t, "editor", id, `{"text":"  Call before delivery\nGate code 12  "}`); code != 200 || m["ok"] != true {
		t.Fatalf("note = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'note' AND actor = 'u1' AND text = $2`,
		id, "Call before delivery\nGate code 12"); n != 1 {
		t.Errorf("the note event is missing or not trimmed (%d)", n)
	}
	// It shows on the timeline of the detail.
	_, m, _ := adminCall(t, "GET", "/admin/orders/{id}", "editor", id, nil, "")
	if evs := m["events"].([]any); len(evs) != 1 || evs[0].(map[string]any)["kind"] != "note" {
		t.Errorf("events = %v", evs)
	}
	// An open checkout has no number yet and takes no note; an unknown id is 404.
	open, _ := seedOrder(t, e, seedOrd{Status: "pending", Hold: "held"})
	for _, bad := range []int64{open, 999999} {
		if code, _ := notePost(t, "owner", bad, `{"text":"x"}`); code != 404 {
			t.Errorf("note on %d = %d, want 404", bad, code)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM order_events`); n != 1 {
		t.Errorf("events = %d, want 1", n)
	}
}

func TestNoteTooLong400(t *testing.T) {
	h := newFakeHost(t)
	for _, body := range []string{
		`{"text":""}`, `{"text":"   "}`, `{"text":"` + strings.Repeat("a", 1001) + `"}`, `{"text":"bell\u0007"}`,
		`{}`, `{"text":"x","extra":1}`, `not json`,
	} {
		if code, _ := notePost(t, "owner", 5, body); code != 400 {
			t.Errorf("note %.30q = %d, want 400", body, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused note ran %d queries", len(h.calls))
	}
	// 1000 characters (counted as characters, not bytes) fit.
	h.answer = func(c call) (string, error) { return `{"done":true}`, nil }
	if code, _ := notePost(t, "owner", 5, `{"text":"`+strings.Repeat("é", 1000)+`"}`); code != 200 {
		t.Errorf("1000 characters = %d, want 200", code)
	}
}

// A staff note is for staff: no buyer mail and not the /order page carries it.
func TestPGNoteNeverInBuyerMailOrOrderPage(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, tok := seedOrder(t, e, seedOrd{})
	const secret = "staff-only-remark-zx81"
	if code, _ := notePost(t, "owner", id, `{"text":"`+secret+`"}`); code != 200 {
		t.Fatal("note")
	}
	if code, _ := shipPost(t, id, `{"tracking_url":"https://track.example/1"}`); code != 200 {
		t.Fatal("ship")
	}
	fid := count(t, e, `SELECT id FROM fulfilments WHERE order_id = $1`, id)
	for _, c := range []struct{ kind, detail string }{
		{mailOrderShipped, strconv.FormatInt(fid, 10)}, {mailOrderConfirmed, ""}, {mailOrderRefunded, "500"},
	} {
		m, ok, err := compose(c.kind, id, c.detail)
		if err != nil || !ok {
			t.Fatalf("compose %s = %v %v", c.kind, ok, err)
		}
		if b, _ := json.Marshal(m); strings.Contains(string(b), secret) {
			t.Errorf("%s mail holds the note: %s", c.kind, b)
		}
	}
	out := orderPage(sdk.PageContext{Path: "/order", Query: map[string]string{"t": tok}})
	if b, _ := json.Marshal(out); strings.Contains(string(b), secret) || !strings.Contains(string(b), "cart_order") {
		t.Errorf("order page = %s", b)
	}
}

func tagsPost(t *testing.T, role string, id int64, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/orders/{id}/tags", role, id, nil, body)
	return code, m
}

func TestPGTagsReplaceAndLimits(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	code, m := tagsPost(t, "editor", id, `{"tags":["Gift"," vip ","gift"]}`)
	if got, _ := json.Marshal(m["tags"]); code != 200 || string(got) != `["Gift","vip"]` {
		t.Fatalf("tags = %d %s", code, got)
	}
	if got := search(t, map[string]string{"tag": "vip"}); !sameIDs(got, id) {
		t.Errorf("tag search = %v", got)
	}
	// The list replaces: an empty one clears.
	if code, _ := tagsPost(t, "owner", id, `{"tags":["late"]}`); code != 200 {
		t.Fatal("replace")
	}
	if tags := count(t, e, `SELECT jsonb_array_length(tags) FROM orders WHERE id = $1`, id); tags != 1 {
		t.Errorf("tags after replace = %d, want 1", tags)
	}
	if code, _ := tagsPost(t, "owner", id, `{"tags":[]}`); code != 200 {
		t.Fatal("clear")
	}
	if n := count(t, e, `SELECT jsonb_array_length(tags) FROM orders WHERE id = $1`, id); n != 0 {
		t.Errorf("tags after clear = %d", n)
	}
	var eleven []string
	for i := range 11 {
		eleven = append(eleven, "t"+strconv.Itoa(i))
	}
	long, _ := json.Marshal(map[string]any{"tags": []string{strings.Repeat("x", 31)}})
	tooMany, _ := json.Marshal(map[string]any{"tags": eleven})
	for _, body := range []string{string(tooMany), string(long), `{"tags":[""]}`, `{"tags":["a\u0007"]}`, `{}`, `{"tags":null}`, `{"tags":"x"}`} {
		if code, _ := tagsPost(t, "owner", id, body); code != 400 {
			t.Errorf("tags %.40q = %d, want 400", body, code)
		}
	}
	// 10 tags and a 30-character tag fit.
	var ten []string
	for i := range 9 {
		ten = append(ten, "t"+strconv.Itoa(i))
	}
	ten = append(ten, strings.Repeat("x", 30))
	okBody, _ := json.Marshal(map[string]any{"tags": ten})
	if code, _ := tagsPost(t, "owner", id, string(okBody)); code != 200 {
		t.Errorf("10 tags = %d, want 200", code)
	}
	if code, _ := tagsPost(t, "owner", 999999, `{"tags":[]}`); code != 404 {
		t.Errorf("unknown order = %d, want 404", code)
	}
}

func bulkShip(t *testing.T, role, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/orders/ship", role, 0, nil, body)
	return code, m
}

func ids(list ...int64) string {
	b, _ := json.Marshal(map[string]any{"ids": list})
	return string(b)
}

func TestPGBulkShipMixed(t *testing.T) {
	e, _ := adminShop(t, nil)
	a, _ := seedOrder(t, e, seedOrd{})
	b, _ := seedOrder(t, e, seedOrd{Status: "paid_short", Lines: []seedLine{{"p1", "", 1, true, 0}, {"p2", "", 3, true, 0}}})
	part, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, true, 0}}})
	collect, _ := seedOrder(t, e, seedOrd{Method: "collection"})
	done, _ := seedOrder(t, e, seedOrd{Status: "shipped"})
	if code, _ := shipPost(t, part, `{"lines":[{"pos":1,"qty":1}]}`); code != 200 {
		t.Fatal("first parcel")
	}
	code, m := bulkShip(t, "editor", ids(a, b, part, collect, done, 999999))
	if code != 200 {
		t.Fatalf("bulk = %d %v", code, m)
	}
	got := func(k string) []int64 {
		var out []int64
		for _, v := range m[k].([]any) {
			out = append(out, int64(v.(float64)))
		}
		return out
	}
	if !sameIDs(got("shipped"), a, b, part) || !sameIDs(got("skipped"), collect, done, 999999) {
		t.Errorf("shipped %v skipped %v", got("shipped"), got("skipped"))
	}
	for _, id := range []int64{a, b, part} {
		if s := count(t, e, `SELECT (status = 'shipped' AND shipped_at IS NOT NULL)::int FROM orders WHERE id = $1`, id); s != 1 {
			t.Errorf("order %d is not shipped", id)
		}
		if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'order_shipped'`, id); n < 1 {
			t.Errorf("order %d queued no mail", id)
		}
	}
	// The partly shipped order got a second parcel with what was left.
	if n := count(t, e, `SELECT count(*) FROM fulfilments WHERE order_id = $1`, part); n != 2 {
		t.Errorf("parcels = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments WHERE order_id IN ($1, $2) AND tracking_url <> ''`, a, b); n != 0 {
		t.Error("a bulk parcel has a tracking link")
	}
	// Run again: everything is skipped and nothing more is written.
	_, m = bulkShip(t, "editor", ids(a, b, part))
	if len(m["shipped"].([]any)) != 0 || len(m["skipped"].([]any)) != 3 {
		t.Errorf("second run = %v", m)
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments`); n != 4 {
		t.Errorf("parcels = %d, want 4", n)
	}
}

func TestBulkShip51Is400(t *testing.T) {
	h := newFakeHost(t)
	var many []int64
	for i := range 51 {
		many = append(many, int64(i+1))
	}
	for name, body := range map[string]string{
		"51": ids(many...), "none": ids(), "dupe": ids(3, 3), "zero": ids(0), "negative": ids(-4),
		"too big": ids(1 << 54), "extra key": `{"ids":[1],"all":true}`, "missing": `{}`,
	} {
		if code, _ := bulkShip(t, "owner", body); code != 400 {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused bulk ship ran %d queries", len(h.calls))
	}
}

// Editors note, tag and bulk ship; the routes need a signed-in user.
func TestEditorCanNoteTagBulkShip(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	if code, _ := notePost(t, "editor", id, `{"text":"ok"}`); code != 200 {
		t.Errorf("editor note = %d", code)
	}
	if code, _ := tagsPost(t, "editor", id, `{"tags":["a"]}`); code != 200 {
		t.Errorf("editor tags = %d", code)
	}
	if code, m := bulkShip(t, "editor", ids(id)); code != 200 || len(m["shipped"].([]any)) != 1 {
		t.Errorf("editor bulk = %d %v", code, m)
	}
	for _, c := range []struct{ pattern string }{{"/admin/orders/{id}/note"}, {"/admin/orders/{id}/tags"}, {"/admin/orders/ship"}} {
		if code, _, _ := adminCall(t, "POST", c.pattern, "", 1, nil, `{}`); code != 403 {
			t.Errorf("%s without a user = %d, want 403", c.pattern, code)
		}
	}
}

// The shipped mail speaks of part of the order only while units remain after
// its parcel: a full single shipment is "Your order ... is on its way".
func TestPGShippedMailWording(t *testing.T) {
	e, _ := adminShop(t, nil)
	subject := func(id int64, n int) string {
		t.Helper()
		fid := count(t, e, `SELECT id FROM (SELECT id, row_number() OVER (ORDER BY id) AS n FROM fulfilments WHERE order_id = $1) x WHERE n = $2`, id, n)
		m, ok, err := compose(mailOrderShipped, id, strconv.FormatInt(fid, 10))
		if err != nil || !ok {
			t.Fatalf("compose: ok %v err %v", ok, err)
		}
		return m.Subject
	}
	single, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, true, 0}}})
	if code, m := shipPost(t, single, `{}`); code != 200 {
		t.Fatalf("ship = %d %v", code, m)
	}
	if got := subject(single, 1); !strings.HasPrefix(got, "Your order ") || !strings.HasSuffix(got, " is on its way") {
		t.Errorf("full single shipment subject = %q", got)
	}
	two, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, true, 0}}})
	shipPost(t, two, `{"lines":[{"pos":1,"qty":2}]}`)
	shipPost(t, two, `{"lines":[{"pos":2,"qty":1}]}`)
	if got := subject(two, 1); !strings.HasPrefix(got, "Part of your order ") {
		t.Errorf("first of two parcels subject = %q", got)
	}
	if got := subject(two, 2); !strings.HasPrefix(got, "Your order ") {
		t.Errorf("last parcel subject = %q", got)
	}
}

func resetPost(role string, id int64, body string) (int, string) {
	r := adminRequest("POST", routeAdminDLReset, role)
	r.PathValues = map[string]string{"id": strconv.FormatInt(id, 10)}
	r.Body = body
	resp, err := serve(r)
	if err != nil {
		panic(err)
	}
	return resp.Status, resp.Body
}

func TestAdminDownloadsResetEditorNoDBCall(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := resetPost("editor", 7, `{"pos":1}`); code != 403 || len(h.calls) != 0 {
		t.Errorf("editor = %d, db calls %d", code, len(h.calls))
	}
}

func TestAdminDownloadsResetArgs(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"download_days":45}`
	h.answer = func(c call) (string, error) {
		if c.sql == sqlDownloadsReset {
			return `{"reset":2}`, nil
		}
		return "null", nil
	}
	code, body := resetPost("owner", 7, `{"pos":1}`)
	if code != 200 || !strings.Contains(body, `"reset":2`) {
		t.Fatalf("reset = %d %s", code, body)
	}
	var c *call
	for i := range h.calls {
		if h.calls[i].sql == sqlDownloadsReset {
			c = &h.calls[i]
		}
	}
	if c == nil || fmt.Sprintf("%v %v %v %v", c.args[0], c.args[1], c.args[3], c.args[4]) != "7 1 45 u1" {
		t.Fatalf("args = %+v", c)
	}
	h.answer = func(c call) (string, error) { return `{"reset":0}`, nil }
	if code, _ := resetPost("owner", 7, `{"pos":1}`); code != 409 {
		t.Errorf("nothing to reset = %d", code)
	}
	for _, bad := range []string{`{}`, `{"pos":0}`, `{"pos":1,"x":1}`, `{"pos":"1"}`} {
		if code, _ := resetPost("owner", 7, bad); code != 400 {
			t.Errorf("%s = %d, want 400", bad, code)
		}
	}
	assertGuardWords(t, sqlDownloadsReset)
}

func TestPGAdminDownloadsReset(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	seed(t, e, `INSERT INTO downloads (order_id, pos, media_id, token_hash, used, counted_at, max_uses, until)
	  VALUES ($1, 1, $2, repeat('a', 64), 5, '2026-12-01T10:00:00Z', 5, '2026-12-10T00:00:00Z'),
	         ($1, 2, $2, repeat('b', 64), 3, '2026-12-01T10:00:00Z', 5, '2026-12-10T00:00:00Z')`, id, fileA)

	if code, _ := resetPost("editor", id, `{"pos":1}`); code != 403 {
		t.Errorf("editor = %d", code)
	}
	if code, body := resetPost("owner", id, `{"pos":1}`); code != 200 {
		t.Fatalf("reset = %d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1 AND pos = 1 AND used = 0 AND counted_at IS NULL
	  AND until = '2027-01-31T12:00:00Z'::timestamptz`, id); n != 1 {
		t.Error("line 1 was not reset to now + download_days")
	}
	if n := count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1 AND pos = 2 AND used = 3`, id); n != 1 {
		t.Error("line 2 changed")
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'status' AND text = 'downloads reset, line 1' AND actor = 'u1'`, id); n != 1 {
		t.Error("no event row")
	}
	// A later expiry is extended, not cut back.
	seed(t, e, `UPDATE downloads SET until = '2027-03-01T00:00:00Z' WHERE order_id = $1 AND pos = 1`, id)
	if code, _ := resetPost("owner", id, `{"pos":1}`); code != 200 {
		t.Fatal("second reset failed")
	}
	if n := count(t, e, `SELECT count(*) FROM downloads WHERE order_id = $1 AND pos = 1 AND until = '2027-03-31T00:00:00Z'::timestamptz`, id); n != 1 {
		t.Error("until did not extend from the later expiry")
	}
	if code, _ := resetPost("owner", id, `{"pos":9}`); code != 409 {
		t.Errorf("line without downloads = %d, want 409", code)
	}
	// A refunded order is refused.
	seed(t, e, `UPDATE orders SET status = 'refunded' WHERE id = $1`, id)
	if code, _ := resetPost("owner", id, `{"pos":1}`); code != 409 {
		t.Errorf("refunded = %d, want 409", code)
	}
	// The order detail lists the downloads for both roles.
	for _, role := range []string{"owner", "editor"} {
		code, m, body := adminCall(t, "GET", "/admin/orders/{id}", role, id, nil, "")
		if ds, _ := m["downloads"].([]any); code != 200 || len(ds) != 2 {
			t.Errorf("%s detail downloads = %d %s", role, code, body)
		}
	}
}

// An order paid partly by a gift card shows its card part and what each side
// can still give back; a card the order sold is listed with its state.
func TestAdminOrderDetailGiftCard(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{Paid: 1000})
	card := seedCardOrder(t, e, id, 3000)
	seed(t, e, `UPDATE gift_cards SET last4 = '4HTE', code_hash = repeat('a', 64) WHERE id = $1`, card)
	seed(t, e, `INSERT INTO gift_cards (initial, balance, currency, order_id, pos, last4, send_at, created_at) VALUES (5000, 5000, 'GBP', $1, 1, '9WDA', now(), now())`, id)
	_, m, body := adminCall(t, "GET", "/admin/orders/{id}", "owner", id, nil, "")
	if m["giftcard_total"] != 3000.0 || m["giftcard_last4"] != "4HTE" || m["card_refundable"] != 3000.0 || m["stripe_refundable"] != 1000.0 || m["can_refund"] != true {
		t.Errorf("detail = %v", m)
	}
	sold := m["sold_cards"].([]any)
	if len(sold) != 1 || sold[0].(map[string]any)["last4"] != "9WDA" || sold[0].(map[string]any)["untouched"] != true || sold[0].(map[string]any)["disabled"] != false {
		t.Errorf("sold cards = %v", sold)
	}
	if strings.Contains(body, "code_hash") || strings.Contains(body, strings.Repeat("a", 64)) {
		t.Error("detail holds a code hash")
	}
}

func TestPGAdminOrdersNotPaidTab(t *testing.T) {
	e, _ := adminShop(t, nil)
	at := func(id int64, age string) {
		seed(t, e, `UPDATE orders SET created_at = $2::timestamptz - $3::interval WHERE id = $1`, id, stamp(now()), age)
	}
	sent, sentTok := seedOrder(t, e, seedOrd{Status: "expired", Hold: "released", Email: "paid@example.com", Lines: []seedLine{{"p1", "", 2, true, 0}}})
	seed(t, e, `UPDATE orders SET email = NULL, checkout_email = 'Sam@Example.test', remind_consent_at = now() WHERE id = $1`, sent)
	at(sent, "2 days")
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES ($1, now(), now())`, sentTok)
	seed(t, e, `INSERT INTO reminders (cart_id, email, consent_at, sent_at) VALUES ($1, 'Sam@Example.test', now(), $2::timestamptz)`, sentTok, "2027-01-01T09:00:00Z")
	cancelled, _ := seedOrder(t, e, seedOrd{Status: "cancelled", Hold: "released", Paid: -1})
	seed(t, e, `UPDATE orders SET paid_at = NULL, paid_amount = NULL, number = NULL, email = NULL, checkout_email = '' WHERE id = $1`, cancelled)
	at(cancelled, "1 day")
	waiting, _ := seedOrder(t, e, seedOrd{Status: "expired", Hold: "released"})
	seed(t, e, `UPDATE orders SET checkout_email = 'late@example.test', remind_consent_at = now() WHERE id = $1`, waiting)
	at(waiting, "3 hours")
	old, _ := seedOrder(t, e, seedOrd{Status: "expired", Hold: "released"})
	at(old, "31 days")
	paidThenCancelled, _ := seedOrder(t, e, seedOrd{Status: "cancelled", Hold: "released"}) // keeps its paid_at
	at(paidThenCancelled, "1 day")
	seedOrder(t, e, seedOrd{Status: "pending", Hold: "held"})
	seedOrder(t, e, seedOrd{}) // a paid order

	for _, role := range []string{"editor", "owner"} {
		code, m, body := adminCall(t, "GET", "/admin/orders", role, 0, map[string]string{"tab": "not_paid"}, "")
		if code != 200 || !sameIDs(rowIDs(m), waiting, cancelled, sent) {
			t.Fatalf("%s: not_paid = %d %s", role, code, body)
		}
	}
	_, m, body := adminCall(t, "GET", "/admin/orders", "editor", 0, map[string]string{"tab": "not_paid"}, "")
	rows := m["rows"].([]any)
	byID := map[int64]map[string]any{}
	for _, r := range rows {
		row := r.(map[string]any)
		byID[int64(row["id"].(float64))] = row
	}
	s := byID[sent]
	if s["email"] != "Sam@Example.test" || s["reminder"] != "sent" || !sameInstant(s["reminder_sent_at"], "2027-01-01T09:00:00Z") || s["items"] != 2.0 || s["status"] != "expired" || s["total"] != 2495.0 || s["ref"] != "" {
		t.Errorf("sent row = %v", s)
	}
	if txt, _ := s["item_text"].(string); !strings.Contains(txt, "× 2") {
		t.Errorf("item_text = %q", txt)
	}
	if byID[waiting]["reminder"] != "waiting" || byID[waiting]["email"] != "late@example.test" || byID[cancelled]["reminder"] != nil || byID[cancelled]["status"] != "cancelled" {
		t.Errorf("rows = %v", byID)
	}
	for _, k := range []string{"token", "cart_id", "stripe_session_id", "payment_intent", "pi_test_", "cs_test_", sentTok} {
		if strings.Contains(body, k) {
			t.Errorf("a Not paid row holds %q", k)
		}
	}
	// A newer order on the cart takes the reminder state: only the newest order of a cart shows it.
	seed(t, e, `UPDATE orders SET cart_id = $2 WHERE id = $1`, waiting, sentTok)
	_, m, _ = adminCall(t, "GET", "/admin/orders", "owner", 0, map[string]string{"tab": "not_paid"}, "")
	for _, r := range m["rows"].([]any) {
		row := r.(map[string]any)
		if int64(row["id"].(float64)) == sent && row["reminder"] != nil {
			t.Errorf("an older order of the cart shows the reminder: %v", row)
		}
	}
	assertGuardWords(t, sqlTabNotPaid)
}

// sameInstant compares a JSON timestamp with an RFC 3339 one, whatever zone the database printed.
func sameInstant(got any, want string) bool {
	g, _ := got.(string)
	a, err1 := time.Parse(time.RFC3339, g)
	b, err2 := time.Parse(time.RFC3339, want)
	return err1 == nil && err2 == nil && a.Equal(b)
}
