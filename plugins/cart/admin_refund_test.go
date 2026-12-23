package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// snapshot is every row of the tables a refund or cancel may touch, as text,
// to compare before and after a call that must change nothing.
func snapshot(t *testing.T, e *pgEnvT) string {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	var s string
	err = tx.QueryRow(ctx, `SELECT (SELECT COALESCE(jsonb_agg(to_jsonb(o) ORDER BY id), '[]') FROM orders o)::text
  || (SELECT COALESCE(jsonb_agg(to_jsonb(l) ORDER BY order_id, pos), '[]') FROM order_lines l)::text
  || (SELECT COALESCE(jsonb_agg(to_jsonb(s) ORDER BY product_id, variant_key), '[]') FROM stock s)::text
  || (SELECT COALESCE(jsonb_agg(to_jsonb(m) ORDER BY id), '[]') FROM mail_queue m)::text
  || (SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY id), '[]') FROM refunds r)::text
  || (SELECT COALESCE(jsonb_agg(to_jsonb(v) ORDER BY at, kind, text), '[]') FROM order_events v)::text`).Scan(&s)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// stripeOK answers every Stripe call with a refund (or a session expiry).
func stripeOK(map[string]any) (string, error) {
	return `{"status":200,"body":"{\"id\":\"re_test_` + strconv.FormatInt(refundSeq.Add(1), 10) + `\"}"}`, nil
}

// refundSeq numbers the refunds the fake Stripe answers with.
var refundSeq atomic.Int64

func stripeStatus(code string) func(map[string]any) (string, error) {
	return func(map[string]any) (string, error) { return `{"status":` + code + `,"body":"{}"}`, nil }
}

func onHand(t *testing.T, e *pgEnvT, product string) int64 {
	t.Helper()
	return count(t, e, `SELECT on_hand FROM stock WHERE product_id = $1 AND variant_key = ''`, product)
}

func refundPost(t *testing.T, role string, id int64, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/orders/{id}/refund", role, id, nil, body)
	return code, m
}

// A full refund with restock: the money and every returned unit land in one
// statement, Stripe got the refund key of the state before, one mail is queued.
func TestAdminRefundFullWithRestock(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	seedStock(t, e, "p2", "", 5)
	id, tok := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, true, 0}}})

	var stockWrites atomic.Int64
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); a != nil {
			if sql, _ := a["sql"].(string); strings.Contains(sql, "UPDATE stock") {
				stockWrites.Add(1)
			}
		}
		return inner(fn, args, out)
	}

	code, m := refundPost(t, "owner", id, `{"amount":2495,"restock":[{"pos":1,"qty":2},{"pos":2,"qty":1}]}`)
	if code != 200 || m["ok"] != true || m["status"] != "refunded" || m["refunded_amount"] != 2495.0 || m["restocked"] != 3.0 {
		t.Fatalf("refund = %d %v", code, m)
	}
	if onHand(t, e, "p1") != 10 || onHand(t, e, "p2") != 6 {
		t.Errorf("on_hand = %d, %d; want 10, 6", onHand(t, e, "p1"), onHand(t, e, "p2"))
	}
	if count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'refunded' AND refunded_amount = 2495 AND paid_amount = 2495`, id) != 1 ||
		count(t, e, `SELECT sum(restocked) FROM order_lines WHERE order_id = $1`, id) != 3 {
		t.Error("the order or its lines were not updated")
	}
	if count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'order_refunded' AND dedupe = 'order_refunded:' || $1::bigint::text || ':2495'`, id) != 1 {
		t.Error("no order_refunded mail with the refunded total in its key")
	}
	if count(t, e, `SELECT count(*) FROM stock_moves WHERE reason = 'restock' AND actor = 'u1' AND ref = (SELECT number::text FROM orders WHERE id = $1)`, id) != 2 ||
		count(t, e, `SELECT delta FROM stock_moves WHERE product_id = 'p1' AND reason = 'restock'`) != 2 {
		t.Error("restock moves are not one per key with the staff id and the order number")
	}
	if stockWrites.Load() != 1 {
		t.Errorf("%d statements wrote stock, want exactly one (the settle statement)", stockWrites.Load())
	}
	if len(*fetches) != 1 {
		t.Fatalf("%d Stripe calls, want 1", len(*fetches))
	}
	c := (*fetches)[0]
	hd := c["headers"].(map[string]string)
	body, _ := url.ParseQuery(c["body"].(string))
	if c["url"] != "https://api.stripe.com/v1/refunds" || hd["Idempotency-Key"] != "cart-refund-"+tok+"-0" ||
		body.Get("amount") != "2495" || body.Get("payment_intent") != "pi_test_"+tok[:8] {
		t.Errorf("Stripe call = %v", c)
	}
	// Nothing left to refund.
	if code, _ := refundPost(t, "owner", id, `{"amount":1}`); code != 409 {
		t.Errorf("refund of a refunded order = %d, want 409", code)
	}
	assertGuardWords(t, settleSQL)
}

// Two part refunds: the restock adds up, never beyond what was sold, and the
// second key ends in the first amount.
func TestSettlePassesTheActor(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"done":true}`)
	if _, err := settle(7, 0, 100, nil, false, mailOrderRefunded, "", "staff-1", 0, 0, nil, false); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 1 || len(h.calls[0].args) != 13 || h.calls[0].args[8] != "staff-1" {
		t.Errorf("calls = %+v", h.calls)
	}
}

func TestAdminRefundPartTwice(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	seedStock(t, e, "p2", "", 5)
	id, tok := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, true, 0}}})

	if code, m := refundPost(t, "owner", id, `{"amount":1000,"restock":[{"pos":1,"qty":1}]}`); code != 200 || m["status"] != "paid" || m["refunded_amount"] != 1000.0 {
		t.Fatalf("first = %d %v", code, m)
	}
	// Two more of p1 would exceed what was sold: refused before Stripe.
	n := len(*fetches)
	if code, _ := refundPost(t, "owner", id, `{"amount":100,"restock":[{"pos":1,"qty":2}]}`); code != 400 {
		t.Errorf("over-restock = %d, want 400", code)
	}
	if len(*fetches) != n {
		t.Error("an over-restock reached Stripe")
	}
	if code, m := refundPost(t, "owner", id, `{"amount":1495,"restock":[{"pos":1,"qty":1},{"pos":2,"qty":1}]}`); code != 200 || m["status"] != "refunded" {
		t.Fatalf("second = %d %v", code, m)
	}
	if onHand(t, e, "p1") != 10 || onHand(t, e, "p2") != 6 {
		t.Errorf("on_hand = %d, %d; want 10, 6", onHand(t, e, "p1"), onHand(t, e, "p2"))
	}
	keys := []string{}
	for _, c := range *fetches {
		keys = append(keys, c["headers"].(map[string]string)["Idempotency-Key"])
	}
	if len(keys) != 2 || keys[0] != "cart-refund-"+tok+"-0" || keys[1] != "cart-refund-"+tok+"-1000" {
		t.Errorf("keys = %v", keys)
	}
	if count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'order_refunded'`, id) != 2 {
		t.Error("each refund queues its own mail")
	}
	// A refund without restock leaves stock alone.
	id2, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 1, true, 0}}})
	if code, _ := refundPost(t, "owner", id2, `{"amount":500}`); code != 200 || onHand(t, e, "p1") != 10 {
		t.Errorf("refund without restock: %d, on_hand %d", code, onHand(t, e, "p1"))
	}
}

// A failed Stripe call changes nothing in the database (ISC-3).
func TestAdminRefundStripeFailureChangesNothing(t *testing.T) {
	for name, fetch := range map[string]func(map[string]any) (string, error){
		"500":      stripeStatus("500"),
		"429":      stripeStatus("429"),
		"400":      stripeStatus("400"),
		"bad body": func(map[string]any) (string, error) { return `{"status":200,"body":"{}"}`, nil },
		"host":     nil,
	} {
		e, fetches := adminShop(t, fetch)
		seedStock(t, e, "p1", "", 8)
		id, _ := seedOrder(t, e, seedOrd{})
		before := snapshot(t, e)
		code, m := refundPost(t, "owner", id, `{"amount":1000,"restock":[{"pos":1,"qty":1}]}`)
		want := 409
		if name == "500" || name == "429" || name == "host" {
			want = 503
		}
		if code != want || m["ok"] != false || len(*fetches) != 1 {
			t.Errorf("%s: %d %v, %d Stripe calls; want %d", name, code, m, len(*fetches), want)
		}
		if after := snapshot(t, e); after != before {
			t.Errorf("%s: the database changed after a failed refund:\n%s\n%s", name, before, after)
		}
	}
}

// What is refused before Stripe is asked: no call, no change.
func TestAdminRefundRefusals(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	seedStock(t, e, "p2", "", 8)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, false, 0}}})
	short, _ := seedOrder(t, e, seedOrd{Status: "paid_short", Hold: "none"})
	free, _ := seedOrder(t, e, seedOrd{Paid: -1, Status: "paid"})
	noCard, _ := seedOrder(t, e, seedOrd{})
	seed(t, e, `UPDATE orders SET payment_intent = NULL WHERE id = $1`, noCard)
	pending, _ := seedOrder(t, e, seedOrd{Status: "pending", Hold: "held"})
	before := snapshot(t, e)

	for name, c := range map[string]struct {
		role string
		id   int64
		body string
		want int
	}{
		"editor":              {"editor", id, `{"amount":100}`, 403},
		"no user":             {"", id, `{"amount":100}`, 403},
		"over":                {"owner", id, `{"amount":2496}`, 400},
		"zero":                {"owner", id, `{"amount":0}`, 400},
		"negative":            {"owner", id, `{"amount":-5}`, 400},
		"fraction":            {"owner", id, `{"amount":10.5}`, 400},
		"no body":             {"owner", id, ``, 400},
		"unknown key":         {"owner", id, `{"amount":100,"total":1}`, 400},
		"restock too many":    {"owner", id, `{"amount":100,"restock":[{"pos":1,"qty":3}]}`, 400},
		"restock negative":    {"owner", id, `{"amount":100,"restock":[{"pos":1,"qty":-1}]}`, 400},
		"restock untracked":   {"owner", id, `{"amount":100,"restock":[{"pos":2,"qty":1}]}`, 400},
		"restock unknown pos": {"owner", id, `{"amount":100,"restock":[{"pos":9,"qty":1}]}`, 400},
		"restock twice":       {"owner", id, `{"amount":100,"restock":[{"pos":1,"qty":1},{"pos":1,"qty":1}]}`, 400},
		"paid_short restock":  {"owner", short, `{"amount":100,"restock":[{"pos":1,"qty":1}]}`, 400},
		"nothing paid":        {"owner", free, `{"amount":100}`, 409},
		"no card":             {"owner", noCard, `{"amount":100}`, 409},
		"pending":             {"owner", pending, `{"amount":100}`, 409},
		"unknown order":       {"owner", 987654, `{"amount":100}`, 404},
	} {
		if code, _ := refundPost(t, c.role, c.id, c.body); code != c.want {
			t.Errorf("%s = %d, want %d", name, code, c.want)
		}
	}
	if len(*fetches) != 0 {
		t.Errorf("%d refused requests reached Stripe", len(*fetches))
	}
	if snapshot(t, e) != before {
		t.Error("a refused refund changed the database")
	}
	// A paid_short order is refunded in money only.
	if code, m := refundPost(t, "owner", short, `{"amount":2495}`); code != 200 || m["status"] != "refunded" || m["restocked"] != 0.0 {
		t.Errorf("paid_short money refund = %d %v", code, m)
	}
	if onHand(t, e, "p1") != 8 {
		t.Error("a paid_short refund moved stock")
	}
}

// The guard: a settle that read an older refunded_amount changes nothing.
func TestSettleStaleStateChangesNothing(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	id, _ := seedOrder(t, e, seedOrd{Refunded: 500})
	before := snapshot(t, e)
	res, err := settle(id, 0, 100, []restockLine{{Pos: 1, Qty: 1}}, false, mailOrderRefunded, "", "u1", 0, 0, nil, false)
	if err != nil || res.Done {
		t.Fatalf("stale settle: done %v err %v", res.Done, err)
	}
	// Over-refund and a cancel that would leave money unrefunded are refused too.
	if res, err := settle(id, 500, 2000, nil, false, mailOrderRefunded, "", "u1", 0, 0, nil, false); err != nil || res.Done {
		t.Errorf("over-refund: done %v err %v", res.Done, err)
	}
	if res, err := settle(id, 500, 0, nil, true, mailOrderCancelled, "", "u1", 0, 0, nil, false); err != nil || res.Done {
		t.Errorf("cancel with money left: done %v err %v", res.Done, err)
	}
	if snapshot(t, e) != before {
		t.Error("a refused settle changed the database")
	}
	// The matching state applies once; the same call again is stale.
	if res, err := settle(id, 500, 100, []restockLine{{Pos: 1, Qty: 1}}, false, mailOrderRefunded, "", "u1", 0, 0, nil, false); err != nil || !res.Done || res.Restocked != 1 {
		t.Fatalf("settle: %+v err %v", res, err)
	}
	if res, _ := settle(id, 500, 100, []restockLine{{Pos: 1, Qty: 1}}, false, mailOrderRefunded, "", "u1", 0, 0, nil, false); res.Done {
		t.Error("the same settle applied twice")
	}
	if onHand(t, e, "p1") != 9 {
		t.Errorf("on_hand = %d, want 9", onHand(t, e, "p1"))
	}
}

// A refund never raises an untracked stock row, and restock stays inside the
// CHECK of order_lines.
func TestSettleSkipsUntrackedStock(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at, tracked) VALUES ('p1', '', 4, 0, now(), false)`)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}}})
	res, err := settle(id, 0, 100, []restockLine{{Pos: 1, Qty: 2}}, false, mailOrderRefunded, "", "u1", 0, 0, nil, false)
	if err != nil || !res.Done {
		t.Fatalf("settle: %+v err %v", res, err)
	}
	if onHand(t, e, "p1") != 4 {
		t.Errorf("an untracked stock row moved to %d", onHand(t, e, "p1"))
	}
}

func cancelPost(t *testing.T, role string, id int64, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/orders/{id}/cancel", role, id, nil, body)
	return code, m
}

func TestAdminCancelHeldCheckout(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at) VALUES ('p1', '', 5, 2, now())`)
	id, tok := seedOrder(t, e, seedOrd{Status: "pending", Hold: "held"})

	// Stripe cannot close the session (the buyer is paying) or does not answer: nothing changes.
	for code, want := range map[string]int{"400": 409, "500": 503} {
		adminFetch = stripeStatus(code)
		before := snapshot(t, e)
		if got, _ := cancelPost(t, "owner", id, ""); got != want || snapshot(t, e) != before {
			t.Errorf("Stripe %s: cancel = %d (want %d) or the database changed", code, got, want)
		}
	}
	adminFetch = stripeOK
	*fetches = nil
	code, m := cancelPost(t, "owner", id, `{}`)
	if code != 200 || m["status"] != "cancelled" {
		t.Fatalf("cancel = %d %v", code, m)
	}
	if len(*fetches) != 1 || (*fetches)[0]["url"] != "https://api.stripe.com/v1/checkout/sessions/cs_test_"+tok[:8]+"/expire" {
		t.Errorf("Stripe calls = %v", *fetches)
	}
	if count(t, e, `SELECT reserved FROM stock WHERE product_id = 'p1'`) != 0 || count(t, e, `SELECT on_hand FROM stock WHERE product_id = 'p1'`) != 5 {
		t.Error("the held units were not released")
	}
	if count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'cancelled' AND hold_state = 'released' AND cancelled_at IS NOT NULL`, id) != 1 ||
		mailKinds(t, e, id) != 0 {
		t.Error("the checkout is not cancelled, or a mail was queued")
	}
	if code, _ := cancelPost(t, "owner", id, ""); code != 409 {
		t.Errorf("cancel twice = %d, want 409", code)
	}
}

func TestAdminCancelPaid(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	seedStock(t, e, "p2", "", 3)
	id, tok := seedOrder(t, e, seedOrd{Refunded: 500, Lines: []seedLine{{"p1", "", 2, true, 1}, {"p2", "", 1, false, 0}}})

	// Money is left and Refund is not ticked: nothing happens.
	before := snapshot(t, e)
	if code, m := cancelPost(t, "owner", id, `{"restock":true}`); code != 409 || !strings.Contains(m["error"].(string), "Refund the rest first") {
		t.Errorf("cancel without refund = %d %v", code, m)
	}
	if code, _ := cancelPost(t, "editor", id, `{"refund":true}`); code != 403 {
		t.Errorf("editor cancel = %d, want 403", code)
	}
	if len(*fetches) != 0 || snapshot(t, e) != before {
		t.Fatal("a refused cancel called Stripe or changed the database")
	}
	// A failed refund changes nothing.
	adminFetch = stripeStatus("400")
	if code, _ := cancelPost(t, "owner", id, `{"refund":true,"restock":true}`); code != 409 || snapshot(t, e) != before {
		t.Errorf("cancel with a refused refund = %d or the database changed", code)
	}
	adminFetch = stripeOK
	*fetches = nil

	code, m := cancelPost(t, "owner", id, `{"refund":true,"restock":true}`)
	if code != 200 || m["status"] != "cancelled" || m["refunded_amount"] != 2495.0 || m["restocked"] != 1.0 {
		t.Fatalf("cancel = %d %v", code, m)
	}
	// One refund of the rest, keyed by what was refunded before.
	if len(*fetches) != 1 {
		t.Fatalf("%d Stripe calls, want 1", len(*fetches))
	}
	body, _ := url.ParseQuery((*fetches)[0]["body"].(string))
	if body.Get("amount") != "1995" || (*fetches)[0]["headers"].(map[string]string)["Idempotency-Key"] != "cart-refund-"+tok+"-500" {
		t.Errorf("Stripe call = %v", (*fetches)[0])
	}
	// One unit of p1 was already restocked: one more goes back; p2 is untracked.
	if onHand(t, e, "p1") != 9 || onHand(t, e, "p2") != 3 {
		t.Errorf("on_hand = %d, %d; want 9, 3", onHand(t, e, "p1"), onHand(t, e, "p2"))
	}
	if count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = 'order_cancelled' AND dedupe = 'order_cancelled:' || $1::bigint::text`, id) != 1 ||
		count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'cancelled' AND cancelled_at IS NOT NULL`, id) != 1 {
		t.Error("order not cancelled with one order_cancelled mail")
	}
	if code, _ := cancelPost(t, "owner", id, `{"refund":true}`); code != 409 {
		t.Errorf("cancel twice = %d, want 409", code)
	}
}

// Without the Restock tick no unit goes back; a fully refunded or free order
// is cancelled without a Stripe call; a paid_short order never restocks.
func TestAdminCancelWithoutMoneyOrRestock(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	plain, _ := seedOrder(t, e, seedOrd{})
	refunded, _ := seedOrder(t, e, seedOrd{Status: "refunded", Refunded: 2495})
	free, _ := seedOrder(t, e, seedOrd{})
	seed(t, e, `UPDATE orders SET paid_amount = 0 WHERE id = $1`, free)
	short, _ := seedOrder(t, e, seedOrd{Status: "paid_short", Hold: "none"})
	ready, _ := seedOrder(t, e, seedOrd{Status: "ready", Method: "collection"})

	if code, m := cancelPost(t, "owner", plain, `{"refund":true}`); code != 200 || m["restocked"] != 0.0 {
		t.Errorf("cancel without restock = %d %v", code, m)
	}
	if onHand(t, e, "p1") != 8 {
		t.Error("stock moved without the Restock tick")
	}
	for name, id := range map[string]int64{"refunded": refunded, "free": free} {
		if code, m := cancelPost(t, "owner", id, ""); code != 200 || m["status"] != "cancelled" {
			t.Errorf("%s: cancel = %d %v", name, code, m)
		}
	}
	if len(*fetches) != 1 { // the plain order's refund only
		t.Errorf("%d Stripe calls, want 1", len(*fetches))
	}
	if code, m := cancelPost(t, "owner", short, `{"refund":true,"restock":true}`); code != 200 || m["restocked"] != 0.0 || onHand(t, e, "p1") != 8 {
		t.Errorf("paid_short cancel = %d %v, on_hand %d", code, m, onHand(t, e, "p1"))
	}
	if code, m := cancelPost(t, "owner", ready, `{"refund":true,"restock":true}`); code != 200 || m["restocked"] != 2.0 || onHand(t, e, "p1") != 10 {
		t.Errorf("ready cancel = %d %v, on_hand %d", code, m, onHand(t, e, "p1"))
	}
}

func TestAdminCancelRefusedStates(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	var ids []int64
	for _, s := range []seedOrd{
		{Status: "shipped"}, {Status: "collected", Method: "collection"}, {Status: "cancelled", Hold: "released"},
		{Status: "expired", Hold: "released"}, {Status: "pending", Hold: "released"},
	} {
		id, _ := seedOrder(t, e, s)
		ids = append(ids, id)
	}
	before := snapshot(t, e)
	for _, id := range ids {
		if code, _ := cancelPost(t, "owner", id, `{"refund":true}`); code != 409 {
			t.Errorf("order %d: cancel = %d, want 409", id, code)
		}
	}
	if code, _ := cancelPost(t, "owner", 987654, ""); code != 404 {
		t.Errorf("unknown order = %d, want 404", code)
	}
	if code, _ := cancelPost(t, "owner", ids[0], `{"refund":"yes"}`); code != 400 {
		t.Errorf("bad body = %d, want 400", code)
	}
	if len(*fetches) != 0 || snapshot(t, e) != before {
		t.Error("a refused cancel called Stripe or changed the database")
	}
	assertGuardWords(t, cancelHeldStmt)
}

// Two part refunds give two refunds rows with distinct Stripe ids, the lines
// and the units put back.
func TestPGRefundRecordsStripeID(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	id, _ := seedOrder(t, e, seedOrd{})
	if code, m := refundPost(t, "owner", id, `{"amount":1000,"restock":[{"pos":1,"qty":1}]}`); code != 200 {
		t.Fatalf("first refund = %d %v", code, m)
	}
	if code, m := refundPost(t, "owner", id, `{"amount":500}`); code != 200 {
		t.Fatalf("second refund = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(DISTINCT stripe_refund_id) FROM refunds WHERE order_id = $1 AND source = 'admin' AND stripe_refund_id LIKE 're\_test\_%'`, id); n != 2 {
		t.Errorf("distinct Stripe refund ids = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM refunds WHERE order_id = $1 AND amount = 1000 AND restocked = 1 AND lines = '[{"pos":1,"qty":1}]'::jsonb`, id); n != 1 {
		t.Error("the first refund row lacks its amount, lines or restocked count")
	}
	if n := count(t, e, `SELECT count(*) FROM refunds WHERE order_id = $1 AND amount = 500 AND restocked = 0 AND lines = '[]'::jsonb`, id); n != 1 {
		t.Error("the second refund row is wrong")
	}
}

func TestPGRefundWritesEvent(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	id, _ := seedOrder(t, e, seedOrd{})
	if code, m := refundPost(t, "owner", id, `{"amount":700}`); code != 200 {
		t.Fatalf("refund = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'refund' AND text = 'refunded 700' AND actor <> '' AND actor <> 'stripe'`, id); n != 1 {
		t.Errorf("refund events = %d, want 1 with the staff user as actor", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1`, id); n != 1 {
		t.Errorf("events = %d, want exactly 1", n)
	}
	// A stale settle writes no event.
	before := snapshot(t, e)
	if res, err := settle(id, 0, 100, nil, false, mailOrderRefunded, "re_stale", "owner-1", 0, 0, nil, false); err != nil || res.Done {
		t.Fatalf("stale settle: %+v %v", res, err)
	}
	if snapshot(t, e) != before {
		t.Error("a refused settle wrote a row")
	}
}

func TestPGCancelWritesStatusEvent(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	id, _ := seedOrder(t, e, seedOrd{})
	if code, m := cancelPost(t, "owner", id, `{"refund":true}`); code != 200 {
		t.Fatalf("cancel = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'status' AND text = 'cancelled'`, id); n != 1 {
		t.Errorf("status events = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM refunds WHERE order_id = $1 AND amount = 2495 AND source = 'admin'`, id); n != 1 {
		t.Error("the cancel refund was not recorded")
	}
}

func TestPGPaymentWritesEvent(t *testing.T) {
	e := openPG(t)
	id, _ := paidOrder(t, e)
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'payment' AND actor = 'stripe' AND text = 'paid 1000'`, id); n != 1 {
		t.Errorf("payment events = %d, want 1", n)
	}
	// A replay of the payment changes nothing, so it adds no event.
	if got, err := sellOrder(paidIn{OrderID: id, Intent: "pi_1", Amount: 1000, Email: "a@example.org"}); err != nil || got != outcomeNoop {
		t.Fatalf("replay = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1`, id); n != 1 {
		t.Errorf("events after a replay = %d, want 1", n)
	}
	// A payment that arrives with the units gone is recorded too.
	seedStock(t, e, "gone", "", 1)
	late := reserveLapsed(t, "gone")
	if _, err := expireHolds(10); err != nil {
		t.Fatal(err)
	}
	if ok, err := markPaidShort(paidIn{OrderID: late, Amount: 700, Email: "g@example.org"}); err != nil || !ok {
		t.Fatalf("markPaidShort = %v %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'payment' AND text = 'paid 700'`, late); n != 1 {
		t.Errorf("paid_short events = %d, want 1", n)
	}
}

// The mail event statement runs on a real database and ignores order 0.
func TestPGMailEventStatement(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	if err := dbExec(sqlMailEvent, id, stamp(now()), mailOrderShipped); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlMailEvent, int64(0), stamp(now()), mailOwnerLowStock); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'mail' AND actor = 'system' AND text = 'order_shipped'`, id); n != 1 {
		t.Errorf("mail events = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events`); n != 1 {
		t.Errorf("events = %d, want 1 (order 0 writes none)", n)
	}
}

// mirrorStripe is a Stripe that lists the given refunds of any charge and
// answers a refund with the id re_x.
func mirrorStripe(rows ...stripeRefundRow) func(map[string]any) (string, error) {
	return func(a map[string]any) (string, error) {
		if a["method"] == "POST" {
			return `{"status":200,"body":"{\"id\":\"re_x\"}"}`, nil
		}
		list, _ := json.Marshal(map[string]any{"data": rows})
		cell, _ := json.Marshal(map[string]any{"status": 200, "body": string(list)})
		return string(cell), nil
	}
}

func mirror(t *testing.T, id int64) string {
	t.Helper()
	f, err := readFlow()
	if err != nil {
		t.Fatal(err)
	}
	out, err := applyChargeRefunded(f, "ch_test_1", id)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The same refund again, under any event id, changes nothing: one row, one
// event, one mail, the amount raised once.
func TestPGMirrorIdempotent(t *testing.T) {
	e, _ := adminShop(t, mirrorStripe(stripeRefundRow{ID: "re_d1", Amount: 700, Status: "succeeded"}))
	id, _ := seedOrder(t, e, seedOrd{})
	if out := mirror(t, id); out != "refunded" {
		t.Fatalf("first mirror = %q", out)
	}
	before := snapshot(t, e)
	if out := mirror(t, id); out != "noop" {
		t.Errorf("second mirror = %q, want noop", out)
	}
	if snapshot(t, e) != before {
		t.Error("a repeated refund changed the database")
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND refunded_amount = 700 AND status = 'paid'`, id); n != 1 {
		t.Error("the order was not raised to 700")
	}
	if n := count(t, e, `SELECT count(*) FROM refunds WHERE order_id = $1 AND source = 'dashboard' AND stripe_refund_id = 're_d1' AND amount = 700`, id); n != 1 {
		t.Error("no dashboard refund row")
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'refund' AND actor = 'stripe'`, id); n != 1 {
		t.Errorf("refund events = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND dedupe = 'order_refunded:' || $1::bigint::text || ':700'`, id); n != 1 {
		t.Error("no order_refunded mail keyed by the refunded total")
	}
}

// An admin refund is in the table with its Stripe id: the webhook that
// follows it finds it and adds nothing.
func TestPGMirrorAfterAdminRefund(t *testing.T) {
	e, _ := adminShop(t, mirrorStripe(stripeRefundRow{ID: "re_x", Amount: 1000, Status: "succeeded"}))
	id, _ := seedOrder(t, e, seedOrd{})
	if code, m := refundPost(t, "owner", id, `{"amount":1000}`); code != 200 {
		t.Fatalf("refund = %d %v", code, m)
	}
	before := snapshot(t, e)
	if out := mirror(t, id); out != "noop" {
		t.Errorf("mirror after an admin refund = %q, want noop", out)
	}
	if snapshot(t, e) != before {
		t.Error("the webhook counted an admin refund twice")
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND refunded_amount = 1000`, id); n != 1 {
		t.Error("refunded_amount is not 1000")
	}
}

func TestPGMirrorFullSetsRefunded(t *testing.T) {
	for _, status := range []string{"paid", "paid_short", "partly_shipped", "shipped", "ready", "collected"} {
		// 3000 is more than was paid: the order stops at what was paid.
		e, _ := adminShop(t, mirrorStripe(stripeRefundRow{ID: "re_d1", Amount: 2000, Status: "succeeded"}, stripeRefundRow{ID: "re_d2", Amount: 1000, Status: "succeeded"}))
		id, _ := seedOrder(t, e, seedOrd{Status: status})
		if out := mirror(t, id); out != "refunded" {
			t.Fatalf("%s: mirror = %q", status, out)
		}
		if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'refunded' AND refunded_amount = 2495 AND paid_amount = 2495`, id); n != 1 {
			t.Errorf("%s: a full dashboard refund did not end as refunded at the paid amount", status)
		}
		if n := count(t, e, `SELECT count(*) FROM refunds WHERE order_id = $1 AND source = 'dashboard'`, id); n != 2 {
			t.Errorf("%s: dashboard refund rows = %d, want 2", status, n)
		}
	}
}

func TestPGMirrorCancelledKeepsStatus(t *testing.T) {
	e, _ := adminShop(t, mirrorStripe(stripeRefundRow{ID: "re_d1", Amount: 2495, Status: "succeeded"}))
	id, _ := seedOrder(t, e, seedOrd{Status: "cancelled"})
	if out := mirror(t, id); out != "refunded" {
		t.Fatalf("mirror = %q", out)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'cancelled' AND refunded_amount = 2495`, id); n != 1 {
		t.Error("a cancelled order changed status or missed the refunded amount")
	}
}

// seedBackfilled is an order refunded under 0.1: refunded_amount is set and
// the migration's refund row has no Stripe id.
func seedBackfilled(t *testing.T, e *pgEnvT, refunded int64) int64 {
	t.Helper()
	id, _ := seedOrder(t, e, seedOrd{Refunded: refunded})
	seed(t, e, `INSERT INTO refunds (order_id, amount, source) VALUES ($1, $2, 'admin')`, id, refunded)
	return id
}

// A refund of 0.1 has no id in the table. After an admin refund, the webhook
// lists both and must add nothing: no raise, no mail, no event.
func TestPGMirrorAfterBackfillAndAdminRefund(t *testing.T) {
	e, _ := adminShop(t, mirrorStripe(stripeRefundRow{ID: "re_old", Amount: 300, Status: "succeeded"}, stripeRefundRow{ID: "re_x", Amount: 200, Status: "succeeded"}))
	id := seedBackfilled(t, e, 300)
	if code, m := refundPost(t, "owner", id, `{"amount":200}`); code != 200 {
		t.Fatalf("refund = %d %v", code, m)
	}
	mails := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = $2`, id, mailOrderRefunded)
	events := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1`, id)
	if out := mirror(t, id); out != "noop" {
		t.Errorf("mirror = %q, want noop", out)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND refunded_amount = 500 AND status = 'paid'`, id); n != 1 {
		t.Error("refunded_amount is not 500: the old refund was counted twice")
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = $2`, id, mailOrderRefunded); n != mails {
		t.Error("the webhook queued a refund mail")
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1`, id); n != events {
		t.Error("the webhook wrote an event")
	}
}

// Only the dashboard refund is new after a backfill: 300 + 100 = 400.
func TestPGMirrorAfterBackfillAndDashboardRefund(t *testing.T) {
	e, _ := adminShop(t, mirrorStripe(stripeRefundRow{ID: "re_old", Amount: 300, Status: "succeeded"}, stripeRefundRow{ID: "re_dash", Amount: 100, Status: "succeeded"}))
	id := seedBackfilled(t, e, 300)
	if out := mirror(t, id); out != "refunded" {
		t.Fatalf("mirror = %q", out)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND refunded_amount = 400`, id); n != 1 {
		t.Error("refunded_amount is not 400")
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND dedupe = 'order_refunded:' || $1::bigint::text || ':400'`, id); n != 1 {
		t.Error("no refund mail for 400")
	}
}

// The back-order that is refunded and restocked leaves nothing to ship: the
// partly shipped order becomes shipped, dated by its last parcel.
func TestPGRefundRestockFinishesPartlyShipped(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	seedStock(t, e, "p2", "", 5)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 1, true, 0}, {"p2", "", 1, true, 0}}})
	if code, m := shipPost(t, id, `{"lines":[{"pos":1,"qty":1}]}`); code != 200 || m["status"] != "partly_shipped" {
		t.Fatalf("parcel = %d %v", code, m)
	}
	code, m := refundPost(t, "owner", id, `{"amount":1000,"restock":[{"pos":2,"qty":1}]}`)
	if code != 200 || m["status"] != "shipped" {
		t.Fatalf("refund = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM orders o WHERE id = $1 AND status = 'shipped' AND shipped_at = (SELECT max(shipped_at) FROM fulfilments WHERE order_id = o.id)`, id); n != 1 {
		t.Error("the order is not shipped at the time of its last parcel")
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'status' AND text = 'shipped'`, id); n != 1 {
		t.Errorf("shipped events = %d, want 1", n)
	}
}

// A shipped unit that came back and was restocked is not "left to ship", and
// does not stop the other lines from going out.
func TestPGReturnedShippedUnitDoesNotBlockShipping(t *testing.T) {
	for _, body := range []string{`{}`, `{"lines":[{"pos":2,"qty":1}]}`} {
		e, _ := adminShop(t, stripeOK)
		seedStock(t, e, "p1", "", 5)
		id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 1, true, 0}, {"p2", "", 1, true, 0}}})
		if code, m := shipPost(t, id, `{"lines":[{"pos":1,"qty":1}]}`); code != 200 {
			t.Fatalf("parcel = %d %v", code, m)
		}
		code, m := refundPost(t, "owner", id, `{"amount":1000,"restock":[{"pos":1,"qty":1}]}`)
		if code != 200 || m["status"] != "partly_shipped" {
			t.Fatalf("refund = %d %v", code, m)
		}
		if code, m := shipPost(t, id, body); code != 200 || m["status"] != "shipped" {
			t.Errorf("ship %s = %d %v, want 200 shipped", body, code, m)
		}
	}
}

// A back-ordered line of a paid_short order that is refunded cannot go back to
// stock; "nothing more to send" closes the order at the last parcel's time,
// with no mail, and only for a partly shipped order.
func TestPGFinishPartlyShipped(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	id, _ := seedOrder(t, e, seedOrd{Status: "paid_short", Hold: "none", Lines: []seedLine{{"p1", "", 1, true, 0}, {"p2", "", 1, true, 0}}})
	if code, _ := shipPost(t, id, `{"finish":true}`); code != 409 {
		t.Errorf("finish on a paid_short order = %d, want 409", code)
	}
	if code, m := shipPost(t, id, `{"lines":[{"pos":1,"qty":1}]}`); code != 200 || m["status"] != "partly_shipped" {
		t.Fatalf("parcel = %d %v", code, m)
	}
	if code, m := refundPost(t, "owner", id, `{"amount":1000}`); code != 200 || m["status"] != "partly_shipped" {
		t.Fatalf("refund = %d %v", code, m)
	}
	mails := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1`, id)
	if code, _ := shipPost(t, id, `{"finish":true,"lines":[{"pos":2,"qty":1}]}`); code != 400 {
		t.Errorf("finish with lines = %d, want 400", code)
	}
	if code, m := shipPost(t, id, `{"finish":true}`); code != 200 || m["status"] != "shipped" {
		t.Fatalf("finish = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM orders o WHERE id = $1 AND status = 'shipped' AND shipped_at = (SELECT max(shipped_at) FROM fulfilments WHERE order_id = o.id)`, id); n != 1 {
		t.Error("the order is not shipped at the time of its last parcel")
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments WHERE order_id = $1`, id); n != 1 {
		t.Errorf("fulfilments = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1`, id); n != mails {
		t.Error("finishing sent a mail")
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'status' AND text = 'shipped' AND actor <> ''`, id); n != 1 {
		t.Errorf("shipped events = %d, want 1", n)
	}
	if code, _ := shipPost(t, id, `{"finish":true}`); code != 409 {
		t.Errorf("second finish = %d, want 409", code)
	}
	paid, _ := seedOrder(t, e, seedOrd{})
	if code, _ := shipPost(t, paid, `{"finish":true}`); code != 409 {
		t.Errorf("finish on a paid order = %d, want 409", code)
	}
}

// Two mirrors of the same charge that both wait for the order's row lock count
// the refunds once: the one that waited must use what the first committed.
func TestPGMirrorConcurrentCountsOnce(t *testing.T) {
	e, _ := adminShop(t, mirrorStripe(stripeRefundRow{ID: "re_c", Amount: 10, Status: "succeeded"}, stripeRefundRow{ID: "re_d", Amount: 10, Status: "succeeded"}))
	id, _ := seedOrder(t, e, seedOrd{})
	ctx := context.Background()
	hold, err := pgxpool.New(ctx, os.Getenv(pgEnv))
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	tx, err := hold.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM orders WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	outs := make(chan string, 2)
	for range 2 {
		go func() {
			f, err := readFlow()
			if err != nil {
				t.Error(err)
			}
			out, err := applyChargeRefunded(f, "ch_test_1", id)
			if err != nil {
				t.Error(err)
			}
			outs <- out
		}()
	}
	// Let both statements start, and wait on the lock, before releasing it
	// (asked outside the transaction, whose statistics are a snapshot).
	for i := 0; ; i++ {
		var waiting int
		if err := hold.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= 2 {
			break
		}
		if i > 500 {
			rows, _ := tx.Query(ctx, `SELECT pid, state, wait_event_type, left(query,60) FROM pg_stat_activity WHERE datname = current_database()`)
			for rows.Next() {
				var a, b, c, d any
				rows.Scan(&a, &b, &c, &d)
				t.Log(a, b, c, d)
			}
			t.Fatal("the mirrors did not wait for the lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := []string{<-outs, <-outs}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND refunded_amount = 20`, id); n != 1 {
		t.Errorf("refunded_amount is not 20 (mirrors answered %v)", got)
	}
	if n := count(t, e, `SELECT count(*) FROM order_events WHERE order_id = $1 AND kind = 'refund' AND actor = 'stripe'`, id); n != 1 {
		t.Error("the refund was recorded more than once")
	}
}

// A7: the admin order carries each line's stored discount and net amount, and
// a part refund of the units' net price goes through.
func TestAdminRefundNetOfDiscount(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	seedStock(t, e, "p2", "", 5)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 1, true, 0}, {"p2", "", 1, true, 0}}, Paid: 9135})
	seed(t, e, `UPDATE order_lines SET unit_amount = 7200, discount = 720 WHERE order_id = $1 AND pos = 1`, id)
	seed(t, e, `UPDATE order_lines SET unit_amount = 2400, discount = 240 WHERE order_id = $1 AND pos = 2`, id)
	seed(t, e, `UPDATE orders SET items_total = 9600, discount_code = 'SPRING10', discount_total = 960, total = 9135 WHERE id = $1`, id)

	code, m, _ := adminCall(t, "GET", "/admin/orders/{id}", "owner", id, nil, "")
	if code != 200 || m["discount_code"] != "SPRING10" || m["discount_total"] != 960.0 {
		t.Fatalf("order = %d %v", code, m)
	}
	lines, _ := m["lines"].([]any)
	if len(lines) != 2 {
		t.Fatalf("lines = %v", m["lines"])
	}
	for i, want := range [][2]float64{{720, 6480}, {240, 2160}} {
		l := lines[i].(map[string]any)
		if l["discount"] != want[0] || l["net"] != want[1] {
			t.Errorf("line %d: discount %v net %v, want %v", i+1, l["discount"], l["net"], want)
		}
	}

	code, m = refundPost(t, "owner", id, `{"amount":2160,"restock":[{"pos":2,"qty":1}]}`)
	if code != 200 || m["ok"] != true || m["refunded_amount"] != 2160.0 {
		t.Fatalf("refund = %d %v", code, m)
	}
	if len(*fetches) != 1 || !strings.Contains((*fetches)[0]["body"].(string), "amount=2160") {
		t.Errorf("Stripe calls = %v", *fetches)
	}
	if onHand(t, e, "p2") != 6 || onHand(t, e, "p1") != 8 {
		t.Errorf("on_hand = %d, %d; want 8, 6", onHand(t, e, "p1"), onHand(t, e, "p2"))
	}
}

// seedCardOrder gives a paid order a card part of the given size: the card of 5000 is
// charged for it (balance 5000 - part, one spend move).
func seedCardOrder(t *testing.T, e *pgEnvT, id, part int64) int64 {
	t.Helper()
	seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
	card := cardID(t, e, "0000000000000001")
	seed(t, e, `UPDATE gift_cards SET balance = balance - $2 WHERE id = $1`, card, part)
	seed(t, e, `UPDATE orders SET giftcard_id = $1, giftcard_total = $2 WHERE id = $3`, card, part, id)
	seed(t, e, `INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at) VALUES ($1, $2, $3, 'spend', now())`, card, id, -part)
	return card
}

// A refund of a card-only order makes no Stripe call; a mixed one asks Stripe
// for its part with the key of the state before and gives the rest to the card.
func TestAdminRefundSplitsStripeAndCard(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	id, tok := seedOrder(t, e, seedOrd{Paid: 1000})
	card := seedCardOrder(t, e, id, 3000)

	if code, m := refundPost(t, "owner", id, `{"amount":3001}`); code != 200 || m["status"] != "paid" || m["refunded_amount"] != 1000.0 {
		t.Fatalf("mixed = %d %v", code, m)
	}
	if len(*fetches) != 1 {
		t.Fatalf("%d Stripe calls, want 1", len(*fetches))
	}
	c := (*fetches)[0]
	body, _ := url.ParseQuery(c["body"].(string))
	if c["headers"].(map[string]string)["Idempotency-Key"] != "cart-refund-"+tok+"-0" || body.Get("amount") != "1000" {
		t.Errorf("Stripe call = %v", c)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, card); n != 4001 {
		t.Errorf("balance = %d, want 4001 (2000 left plus 2001 back)", n)
	}
	if code, _ := refundPost(t, "owner", id, `{"amount":1000}`); code != 400 {
		t.Errorf("more than the card holds = %d, want 400", code)
	}
	if code, m := refundPost(t, "owner", id, `{"amount":999}`); code != 200 || m["status"] != "refunded" {
		t.Fatalf("card only = %d %v", code, m)
	}
	if len(*fetches) != 1 {
		t.Errorf("a card-only refund made %d Stripe calls, want none", len(*fetches)-1)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, card); n != 5000 {
		t.Errorf("balance = %d, want 5000", n)
	}
}

// A used sold card refuses the refund before Stripe; an untouched one is taken
// back; an editor is refused.
func TestAdminRefundSoldCards(t *testing.T) {
	e, fetches := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	id, _ := seedOrder(t, e, seedOrd{})
	seed(t, e, `INSERT INTO gift_cards (initial, balance, currency, order_id, pos, send_at, created_at) VALUES (5000, 5000, 'GBP', $1, 1, now(), now()), (5000, 4000, 'GBP', $1, 2, now(), now())`, id)
	fresh := count(t, e, `SELECT min(id) FROM gift_cards`)
	used := count(t, e, `SELECT max(id) FROM gift_cards`)
	seed(t, e, `INSERT INTO gift_card_moves (card_id, order_id, delta, reason, at) VALUES ($1, 99, -1000, 'spend', now())`, used)

	if code, m := refundPost(t, "editor", id, `{"amount":100,"cards":[`+strconv.FormatInt(fresh, 10)+`]}`); code != 403 {
		t.Errorf("editor = %d %v, want 403", code, m)
	}
	code, m := refundPost(t, "owner", id, `{"amount":100,"cards":[`+strconv.FormatInt(used, 10)+`]}`)
	if code != 409 || m["error"] != "A gift card from this order has been used." {
		t.Errorf("used card = %d %v", code, m)
	}
	if len(*fetches) != 0 {
		t.Errorf("%d Stripe calls before the refusal, want 0", len(*fetches))
	}
	if code, m := refundPost(t, "owner", id, `{"amount":100,"cards":[`+strconv.FormatInt(fresh, 10)+`]}`); code != 200 {
		t.Fatalf("take back = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_cards WHERE id = $1 AND disabled_at IS NOT NULL`, fresh); n != 1 {
		t.Error("the untouched card was not disabled")
	}
}
