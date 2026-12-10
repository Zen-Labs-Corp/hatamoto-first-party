package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// adminShop opens a Postgres test schema and puts a shop on top of it: Stripe
// keys in the settings, fetch answering http.fetch (a call fails when it is
// nil) and the site origin for links. fetches records every http.fetch call.
func adminShop(t *testing.T, fetch func(map[string]any) (string, error)) (*pgEnvT, *[]map[string]any) {
	t.Helper()
	e := openPG(t)
	var fetches []map[string]any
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
			if fetch == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := fetch(a)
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
	seed(t, e, `INSERT INTO withdrawals (order_id, requested_at) VALUES ($1, now())`, id)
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
	if len(m["withdrawals"].([]any)) != 1 {
		t.Errorf("withdrawals = %v", m["withdrawals"])
	}
	for _, secret := range []string{tok, "pi_test_", "cs_test_", "payment_intent", "stripe_session", "cart_id", "token"} {
		if strings.Contains(body, secret) {
			t.Errorf("detail holds %q", secret)
		}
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
	for _, s := range []string{sqlTabToPack, sqlTabToCollect, sqlTabShipped, sqlTabAll, sqlTabWithdrawals, sqlAdminOrder} {
		assertGuardWords(t, s)
	}
}
