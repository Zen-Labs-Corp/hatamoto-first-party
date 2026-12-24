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
