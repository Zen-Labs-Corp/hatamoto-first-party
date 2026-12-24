package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"hatamoto.dev/sdk"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go).

func (e *pgEnvT) emitted() []sdk.EventEmitArgs {
	e.emitMu.Lock()
	defer e.emitMu.Unlock()
	return append([]sdk.EventEmitArgs(nil), e.emits...)
}

// eventOrder reserves an order for one unit of a physical product.
func eventOrder(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, err := reserveOrder(orderFor(t, line("pp", "v", 1)))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPGPurchaseQueuesAndEmitsOnce(t *testing.T) {
	e := openPG(t)
	id := eventOrder(t, e)
	key := fmt.Sprintf("cart.purchase-%d-1", id)

	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1 AND name = 'cart.purchase' AND key = $2 AND ref_id = 1 AND emitted_at IS NOT NULL`, id, key); n != 1 {
		t.Fatalf("emitted purchase rows = %d, want 1", n)
	}
	em := e.emitted()
	if len(em) != 1 || em[0].Name != evPurchase || em[0].Key != key {
		t.Fatalf("emits %+v", em)
	}
	var p purchasePayload
	if err := json.Unmarshal(em[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.EventKey != key || p.Email != "a@example.org" || len(p.Lines) != 1 || p.Lines[0].ProductID != "pp" || p.Lines[0].Qty != 1 {
		t.Errorf("payload %+v", p)
	}

	// A replay books nothing, queues nothing and emits nothing.
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeNoop {
		t.Fatalf("replay = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1`, id); n != 1 {
		t.Errorf("rows after a replay = %d, want 1", n)
	}
	if len(e.emitted()) != 1 {
		t.Errorf("emits after a replay = %d, want 1", len(e.emitted()))
	}
}

// A payment of no money (a gift card that covers the order) is booked by the
// same statement and queues the same event.
func TestPGPurchaseWithoutPaymentIntent(t *testing.T) {
	e := openPG(t)
	id := eventOrder(t, e)
	if got, err := sellOrder(paidIn{OrderID: id, Email: "a@example.org"}); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1 AND name = 'cart.purchase'`, id); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
}

func TestPGPurchaseOnPaidShort(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	o := orderFor(t, line("pp", "v", 1))
	o.HoldUntil = now().Add(-1)
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expireHolds(10); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := markPaidShort(paidFor(id)); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1 AND name = 'cart.purchase'`, id); n != 1 {
		t.Errorf("rows = %d, want 1 (the second call changes nothing)", n)
	}
	if len(e.emitted()) != 1 {
		t.Errorf("emits = %d, want 1", len(e.emitted()))
	}
}

// A host that refuses the emit changes neither the sale nor the queue row; a
// later drain publishes it.
func TestPGPurchaseEmitRefusedStaysQueued(t *testing.T) {
	e := openPG(t)
	id := eventOrder(t, e)
	e.emitErr = func(sdk.EventEmitArgs) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'paid'`, id); n != 1 {
		t.Fatal("the order is not paid")
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1 AND emitted_at IS NULL`, id); n != 1 {
		t.Fatalf("unsent rows = %d, want 1", n)
	}
	e.emitErr = nil
	drainEvents(drainCron)
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1 AND emitted_at IS NOT NULL`, id); n != 1 || len(e.emitted()) != 1 {
		t.Fatalf("after the drain: sent rows %d, emits %d", n, len(e.emitted()))
	}
}

func shipOrder(t *testing.T, id int64, body string) {
	t.Helper()
	if code, _, raw := adminCall(t, "POST", "/admin/orders/{id}/ship", "editor", id, nil, body); code != 200 {
		t.Fatalf("ship = %d %s", code, raw)
	}
}

func TestPGShippedQueuesOneEventPerParcel(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{Lines: []seedLine{{"p1", "", 2, true, 0}, {"p2", "", 1, true, 0}}})
	shipOrder(t, id, `{"tracking_url":"https://track.example/t/1","lines":[{"pos":1,"qty":1}]}`)
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1 AND name = 'cart.shipped'`, id); n != 1 {
		t.Fatalf("rows after one parcel = %d, want 1", n)
	}
	shipOrder(t, id, `{"tracking_url":"https://track.example/t/2"}`)
	if n := count(t, e, `SELECT count(DISTINCT key) FROM event_queue WHERE order_id = $1 AND name = 'cart.shipped' AND emitted_at IS NOT NULL`, id); n != 2 {
		t.Fatalf("emitted rows after two parcels = %d, want 2", n)
	}
	em := e.emitted()
	if len(em) != 2 || em[0].Key == em[1].Key {
		t.Fatalf("emits %+v", em)
	}
	var first, second shippedPayload
	_ = json.Unmarshal(em[0].Payload, &first)
	_ = json.Unmarshal(em[1].Payload, &second)
	if len(first.Lines) != 1 || first.Lines[0].Qty != 1 || first.TrackingURL != "https://track.example/t/1" || first.EventKey != em[0].Key {
		t.Errorf("first parcel %+v", first)
	}
	if len(second.Lines) != 2 || second.Lines[0].Qty != 1 || second.Lines[1].Qty != 1 || second.TrackingURL != "https://track.example/t/2" {
		t.Errorf("second parcel %+v", second)
	}
}

// A bulk ship drains once: at most drainInline emits in the call, the rest
// stays queued for the cron.
func TestPGBulkShipDrainsOnce(t *testing.T) {
	e, _ := adminShop(t, nil)
	var list []int64
	for i := 0; i < 20; i++ {
		id, _ := seedOrder(t, e, seedOrd{})
		list = append(list, id)
	}
	// Only 20 orders fit in the budget of one request; 50 is the cap.
	if code, m := bulkShip(t, "editor", ids(list...)); code != 200 || len(m["shipped"].([]any)) != 20 {
		t.Fatalf("bulk = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE name = 'cart.shipped'`); n != 20 {
		t.Fatalf("rows = %d, want 20", n)
	}
	if n := len(e.emitted()); n != drainInline {
		t.Fatalf("emits in the call = %d, want %d", n, drainInline)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE emitted_at IS NULL`); n != 20-drainInline {
		t.Fatalf("unsent = %d", n)
	}
}

func TestPGRefundQueuesOneEventWithRestockLines(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	seedStock(t, e, "p1", "", 8)
	id, _ := seedOrder(t, e, seedOrd{})
	if code, m := refundPost(t, "owner", id, `{"amount":1000,"restock":[{"pos":1,"qty":1}]}`); code != 200 {
		t.Fatalf("refund = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue q JOIN refunds r ON r.id = q.ref_id WHERE q.order_id = $1 AND q.name = 'cart.refunded' AND q.key = 'cart.refunded-' || $1::bigint || '-' || r.id AND q.emitted_at IS NOT NULL`, id); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	em := e.emitted()
	if len(em) != 1 {
		t.Fatalf("emits %+v", em)
	}
	var p refundedPayload
	_ = json.Unmarshal(em[0].Payload, &p)
	if p.Amount != 1000 || p.Source != "admin" || len(p.Lines) != 1 || p.Lines[0].Qty != 1 || p.EventKey != em[0].Key {
		t.Errorf("payload %+v", p)
	}
}

func TestPGCancelWithMoneyQueuesOneEvent(t *testing.T) {
	e, _ := adminShop(t, stripeOK)
	id, _ := seedOrder(t, e, seedOrd{})
	if code, m := cancelPost(t, "owner", id, `{"refund":true}`); code != 200 {
		t.Fatalf("cancel = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1 AND name = 'cart.refunded'`, id); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
}

// A refund that only goes back to the gift card has no refunds row and no event.
func TestPGCardOnlyRefundQueuesNoEvent(t *testing.T) {
	e := openPG(t)
	id, _ := cardPaid(t, e, "0000000000000001", 5000, 0)
	if res, err := settle(id, 0, 0, nil, false, mailOrderRefunded, "", "u1", 5000, 0, nil, false); err != nil || !res.Done {
		t.Fatalf("refund = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE name = 'cart.refunded'`); n != 0 {
		t.Errorf("rows = %d, want 0", n)
	}
}

func TestPGDashboardRefundsQueueOneEventEach(t *testing.T) {
	e, _ := adminShop(t, mirrorStripe(
		stripeRefundRow{ID: "re_d1", Amount: 700, Status: "succeeded"},
		stripeRefundRow{ID: "re_d2", Amount: 300, Status: "succeeded"}))
	id, _ := seedOrder(t, e, seedOrd{})
	if out := mirror(t, id); out != "refunded" {
		t.Fatalf("mirror = %q", out)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1 AND name = 'cart.refunded' AND emitted_at IS NOT NULL`, id); n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
	for _, em := range e.emitted() {
		var p refundedPayload
		_ = json.Unmarshal(em.Payload, &p)
		if p.Source != "dashboard" || len(p.Lines) != 0 || p.Lines == nil {
			t.Errorf("payload %+v", p)
		}
	}
	if out := mirror(t, id); out != "noop" {
		t.Fatalf("replay = %q", out)
	}
	if n := count(t, e, `SELECT count(*) FROM event_queue WHERE order_id = $1`, id); n != 2 || len(e.emitted()) != 2 {
		t.Errorf("after a replay: rows %d, emits %d, want 2 and 2", n, len(e.emitted()))
	}
}

// The checkout newsletter tick reaches cart.purchase, ticked or not.
func TestPGPurchaseCarriesNewsletterConsent(t *testing.T) {
	for _, ticked := range []bool{true, false} {
		e := openPG(t)
		seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
		seedStock(t, e, "pp", "v", 10)
		o := orderFor(t, line("pp", "v", 1))
		o.NewsConsent = ticked
		id, err := reserveOrder(o)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
			t.Fatalf("sell = %q %v", got, err)
		}
		em := e.emitted()
		if len(em) != 1 {
			t.Fatalf("ticked=%v: emits %+v", ticked, em)
		}
		var p purchasePayload
		if err := json.Unmarshal(em[0].Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.NewsletterConsent != ticked {
			t.Errorf("ticked=%v: newsletter_consent = %v", ticked, p.NewsletterConsent)
		}
	}
}
