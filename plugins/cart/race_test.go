package main

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one. They prove the stock guarantees the fake-host tests
// cannot: concurrent statements never oversell and never leave a partial hold.

func seedStock(t *testing.T, e *pgEnvT, product, variant string, onHand int) {
	t.Helper()
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at) VALUES ($1, $2, $3, 0, now())`, product, variant, onHand)
}

func reservedOf(t *testing.T, e *pgEnvT, product, variant string) int64 {
	t.Helper()
	return count(t, e, `SELECT reserved FROM stock WHERE product_id = $1 AND variant_key = $2`, product, variant)
}

// stockIntact fails when any row broke the CHECK (it cannot, but a statement
// that bypassed it would show here).
func stockIntact(t *testing.T, e *pgEnvT) {
	t.Helper()
	if n := count(t, e, `SELECT count(*) FROM stock WHERE reserved > on_hand OR reserved < 0`); n != 0 {
		t.Errorf("%d stock rows with reserved outside 0..on_hand", n)
	}
}

func orderFor(t *testing.T, lines ...holdLine) newOrder {
	t.Helper()
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	o := sampleOrder()
	o.Token, o.CartID, o.Lines, o.HoldUntil = tok, tok, lines, now().Add(31*time.Minute) // one cart per order
	o.Items, o.Total = 1000, 1000
	return o
}

func line(product, variant string, qty int) holdLine {
	return holdLine{ProductID: product, VariantKey: variant, Name: product, Unit: 1000, Qty: qty}
}

// raceReserve fires every order at once behind a start barrier and returns
// how many were held and how many came back short. Any other error fails.
func raceReserve(t *testing.T, orders []newOrder) (held, short int) {
	t.Helper()
	errs := make([]error, len(orders))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, o := range orders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = reserveOrder(o)
		}()
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		switch {
		case err == nil:
			held++
		case errors.Is(err, errShort):
			short++
		default:
			t.Errorf("reserve %d: %v", i, err)
		}
	}
	return held, short
}

func TestPGMigrationsApply(t *testing.T) {
	e := openPG(t)
	for _, tbl := range []string{"carts", "cart_lines", "stock", "orders", "order_lines", "zones", "pickup_locations", "withdrawals", "stripe_events", "mail_queue", "product_options", "variants", "stock_moves"} {
		if n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl); n != 1 {
			t.Errorf("table %s missing in schema %s", tbl, e.schema)
		}
	}
	var got struct{ N int }
	if err := dbJSON(`SELECT jsonb_build_object('n', (SELECT count(*) FROM orders))`, &got); err != nil || got.N != 0 {
		t.Fatalf("dbJSON through the fake host = %+v, %v", got, err)
	}
}

// A double submit of one cart holds stock once: the index refuses the second
// hold and the statement leaves neither an order nor reserved units.
func TestRaceOneHoldPerCart(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 50)
	orders := make([]newOrder, 20)
	for i := range orders {
		orders[i] = orderFor(t, line("p1", "", 2))
		orders[i].CartID = liveID
	}
	errs := make([]error, len(orders))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range orders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = reserveOrder(orders[i])
		}()
	}
	close(start)
	wg.Wait()
	held := 0
	for i, err := range errs {
		switch {
		case err == nil:
			held++
		case errors.Is(err, errCartHeld):
		default:
			t.Errorf("reserve %d: %v", i, err)
		}
	}
	if held != 1 {
		t.Errorf("held = %d, want 1", held)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE hold_state = 'held'`); n != 1 {
		t.Errorf("held orders = %d, want 1", n)
	}
	if r := reservedOf(t, e, "p1", ""); r != 2 {
		t.Errorf("reserved = %d, want 2 (one hold)", r)
	}
	stockIntact(t, e)
}

// ISC-1: 100 parallel reserves for the last 3 units make exactly 3 held orders.
func TestRaceLastThree(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 3)
	orders := make([]newOrder, 100)
	for i := range orders {
		orders[i] = orderFor(t, line("p1", "", 1))
	}
	held, short := raceReserve(t, orders)
	if held != 3 || short != 97 {
		t.Fatalf("held %d, short %d; want 3 and 97", held, short)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE hold_state = 'held' AND status = 'pending'`); n != 3 {
		t.Errorf("held orders = %d, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines`); n != 3 {
		t.Errorf("order lines = %d, want 3", n)
	}
	if r := reservedOf(t, e, "p1", ""); r != 3 {
		t.Errorf("reserved = %d, want 3", r)
	}
	stockIntact(t, e)
}

// ISC-2: a cart with one short line creates no order and changes no stock row.
func TestRaceMultiLineShort(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "a", "", 50)
	seedStock(t, e, "b", "", 1)
	orders := make([]newOrder, 40)
	for i := range orders {
		orders[i] = orderFor(t, line("a", "", 1), line("b", "", 2))
	}
	held, short := raceReserve(t, orders)
	if held != 0 || short != 40 {
		t.Fatalf("held %d, short %d; want 0 and 40", held, short)
	}
	if n := count(t, e, `SELECT count(*) FROM orders`) + count(t, e, `SELECT count(*) FROM order_lines`); n != 0 {
		t.Errorf("%d order rows written by short carts", n)
	}
	if a, b := reservedOf(t, e, "a", ""), reservedOf(t, e, "b", ""); a != 0 || b != 0 {
		t.Errorf("reserved a=%d b=%d, want 0 and 0", a, b)
	}
	stockIntact(t, e)
}

// Carts that lock the same two products in opposite line order must not
// deadlock each other or oversell.
func TestRaceCrossOrder(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "a", "", 10)
	seedStock(t, e, "b", "", 10)
	orders := make([]newOrder, 60)
	for i := range orders {
		if i%2 == 0 {
			orders[i] = orderFor(t, line("a", "", 1), line("b", "", 1))
		} else {
			orders[i] = orderFor(t, line("b", "", 1), line("a", "", 1))
		}
	}
	held, short := raceReserve(t, orders)
	if held != 10 || short != 50 {
		t.Fatalf("held %d, short %d; want 10 and 50", held, short)
	}
	if a, b := reservedOf(t, e, "a", ""), reservedOf(t, e, "b", ""); a != 10 || b != 10 {
		t.Errorf("reserved a=%d b=%d, want 10 each", a, b)
	}
	stockIntact(t, e)
}

func TestPGUntrackedLine(t *testing.T) {
	e := openPG(t)
	o := orderFor(t, line("ghost", "", 2))
	if _, err := reserveOrder(o); !errors.Is(err, errShort) {
		t.Fatalf("no stock row, untracked off = %v, want errShort", err)
	}
	o = orderFor(t, line("ghost", "", 2))
	o.Untracked = true
	if _, err := reserveOrder(o); err != nil {
		t.Fatalf("untracked on = %v", err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE tracked = false`); n != 1 {
		t.Errorf("untracked lines = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stock`); n != 0 {
		t.Errorf("a stock row was created: %d", n)
	}
}

// The flag of a product is copied onto its order line when the hold is made.
func TestPGLineNoWithdrawal(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	seedStock(t, e, "p2", "", 5)
	flagged := line("p1", "", 1)
	flagged.NoWithdrawal = true
	if _, err := reserveOrder(orderFor(t, flagged, line("p2", "", 1))); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE no_withdrawal`); n != 1 {
		t.Errorf("flagged lines = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE no_withdrawal AND product_id = 'p1'`); n != 1 {
		t.Errorf("the flag is on the wrong line")
	}
}

// reserveLapsed holds one unit with a hold that already ended.
func reserveLapsed(t *testing.T, product string) int64 {
	t.Helper()
	o := orderFor(t, line(product, "", 1))
	o.HoldUntil = now().Add(-time.Minute)
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// ISC-3 and ISC-4: lapsed holds are released once; later releases change nothing.
func TestPGExpireIdempotent(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	a, b := reserveLapsed(t, "p1"), reserveLapsed(t, "p1")
	live := orderFor(t, line("p1", "", 1))
	if _, err := reserveOrder(live); err != nil {
		t.Fatal(err)
	}
	if r := reservedOf(t, e, "p1", ""); r != 3 {
		t.Fatalf("reserved = %d, want 3", r)
	}
	var wg sync.WaitGroup
	counts := make([]int, 5)
	for i := range counts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := expireHolds(10)
			if err != nil {
				t.Error(err)
			}
			counts[i] = res.Count
		}()
	}
	wg.Wait()
	total := 0
	for _, c := range counts {
		total += c
	}
	if total != 2 {
		t.Fatalf("5 parallel expiry runs released %d holds, want 2", total)
	}
	if r := reservedOf(t, e, "p1", ""); r != 1 {
		t.Errorf("reserved = %d, want 1 (the live hold)", r)
	}
	if res, _ := expireHolds(10); res.Count != 0 {
		t.Errorf("second run released %d", res.Count)
	}
	if ok, err := releaseHold(a, ""); err != nil || ok {
		t.Errorf("release after expiry = %v %v, want false", ok, err)
	}
	if ok, _ := releaseHold(b, "cs_x"); ok {
		t.Error("release of a released order reported true")
	}
	if r := reservedOf(t, e, "p1", ""); r != 1 {
		t.Errorf("reserved = %d after replays, want 1", r)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE status = 'expired' AND hold_state = 'released'`); n != 2 {
		t.Errorf("expired orders = %d, want 2", n)
	}
	stockIntact(t, e)
}

// ISC-4: an event for a replaced session does nothing; the current one releases.
func TestPGReleaseSessionAndCart(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	id, err := reserveOrder(orderFor(t, line("p1", "", 2)))
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE orders SET stripe_session_id = 'cs_new' WHERE id = $1`, id)
	if ok, err := releaseHold(id, "cs_old"); err != nil || ok {
		t.Fatalf("old session released = %v %v", ok, err)
	}
	if r := reservedOf(t, e, "p1", ""); r != 2 {
		t.Fatalf("reserved = %d, want 2", r)
	}
	if ok, err := releaseHold(id, "cs_new"); err != nil || !ok {
		t.Fatalf("current session released = %v %v", ok, err)
	}
	if r := reservedOf(t, e, "p1", ""); r != 0 {
		t.Errorf("reserved = %d, want 0", r)
	}
	// A second checkout of the same cart releases its earlier pending order.
	first := orderFor(t, line("p1", "", 3))
	if _, err := reserveOrder(first); err != nil {
		t.Fatal(err)
	}
	sessions, err := releaseCartPending(first.CartID)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("releaseCartPending = %v %v", sessions, err)
	}
	if r := reservedOf(t, e, "p1", ""); r != 0 {
		t.Errorf("reserved = %d after cart release, want 0", r)
	}
	stockIntact(t, e)
}

func TestPGSellHeld(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	o := orderFor(t, line("p1", "", 2))
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES ($1, now(), now())`, o.CartID)
	seed(t, e, `INSERT INTO cart_lines (cart_id, product_id, variant_key, qty, price_seen, added_at) VALUES ($1, 'p1', '', 2, 1000, now())`, o.CartID)
	p := paidIn{OrderID: id, Intent: "pi_1", Amount: 1000, Email: "a@example.org", OwnerMail: true, AddressCheck: true}
	got, err := sellOrder(p)
	if err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if again, err := sellOrder(p); err != nil || again != outcomeNoop {
		t.Errorf("replay = %q %v, want noop", again, err)
	}
	if n := count(t, e, `SELECT on_hand FROM stock WHERE product_id = 'p1'`); n != 3 {
		t.Errorf("on_hand = %d, want 3", n)
	}
	if r := reservedOf(t, e, "p1", ""); r != 0 {
		t.Errorf("reserved = %d, want 0", r)
	}
	if n := count(t, e, `SELECT number FROM orders WHERE id = $1 AND status = 'paid' AND hold_state = 'sold'`, id); n != 1001 {
		t.Errorf("order number = %d, want 1001", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1`, id); n != 3 {
		t.Errorf("mail rows = %d, want 3 (confirmed, new order, address check)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cart_lines`); n != 0 {
		t.Errorf("cart lines left = %d, want 0", n)
	}
	// One sale move for the key, with the units and the order number.
	if n := count(t, e, `SELECT count(*) FROM stock_moves WHERE product_id = 'p1' AND variant_key = '' AND delta = -2 AND reason = 'sale' AND ref = '1001' AND actor = 'system'`); n != 1 {
		t.Errorf("sale moves = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_moves`); n != 1 {
		t.Errorf("stock moves = %d, want 1 (the replay wrote none)", n)
	}
	stockIntact(t, e)
}

// A back-ordered or untracked line changes no stock row, so it writes no move.
func TestPGSellWritesNoMoveWithoutAStockChange(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "c", 0)
	seedContinue(t, e, "p1", "c")
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p1', 'u', 0, 0, false, now())`)
	o := orderFor(t, continueLine("p1", "c", 1), continueLine("p1", "u", 1), line("p1", "t", 1))
	seedStock(t, e, "p1", "t", 4)
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := sellOrder(paidIn{OrderID: id, Amount: 1000, Email: "a@example.org"}); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_moves`); n != 1 {
		t.Errorf("stock moves = %d, want 1 (the tracked key only)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_moves WHERE variant_key = 't' AND delta = -1 AND reason = 'sale'`); n != 1 {
		t.Error("no sale move for the tracked key")
	}
}

// ISC-5: a payment after release sells the stock if free, else paid_short, once.
func TestPGLateSellOrShort(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "free", "", 2)
	seedStock(t, e, "gone", "", 1)

	lateFree := reserveLapsed(t, "free")
	lateGone := reserveLapsed(t, "gone")
	if res, err := expireHolds(10); err != nil || res.Count != 2 {
		t.Fatalf("expire = %+v %v", res, err)
	}
	// Someone else takes the last "gone" unit while the first buyer is paying.
	if _, err := reserveOrder(orderFor(t, line("gone", "", 1))); err != nil {
		t.Fatal(err)
	}

	pf := paidIn{OrderID: lateFree, Amount: 1000, Email: "f@example.org", OwnerMail: true}
	if got, err := sellOrder(pf); err != nil || got != outcomeLateSold {
		t.Fatalf("late sale with free stock = %q %v", got, err)
	}
	if n := count(t, e, `SELECT on_hand FROM stock WHERE product_id = 'free'`); n != 1 {
		t.Errorf("on_hand = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_moves WHERE product_id = 'free' AND delta = -1 AND reason = 'sale' AND ref <> ''`); n != 1 {
		t.Errorf("late sale moves = %d, want 1", n)
	}
	if got, err := sellOrder(pf); err != nil || got != outcomeNoop {
		t.Errorf("replay = %q %v", got, err)
	}

	pg := paidIn{OrderID: lateGone, Amount: 1000, Email: "g@example.org", OwnerMail: true}
	if _, err := sellOrder(pg); !errors.Is(err, errShort) {
		t.Fatalf("late sale without stock = %v, want errShort", err)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_moves WHERE product_id = 'gone'`); n != 0 {
		t.Errorf("a refused sale wrote %d moves", n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'expired'`, lateGone); n != 1 {
		t.Error("a refused late sale changed the order")
	}
	if ok, err := markPaidShort(pg); err != nil || !ok {
		t.Fatalf("markPaidShort = %v %v", ok, err)
	}
	if ok, err := markPaidShort(pg); err != nil || ok {
		t.Errorf("markPaidShort replay = %v %v, want false", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE kind = 'owner_paid_short' AND order_id = $1`, lateGone); n != 1 {
		t.Errorf("owner_paid_short rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'paid_short' AND hold_state = 'none'`, lateGone); n != 1 {
		t.Error("order is not paid_short")
	}
	if got, err := sellOrder(pg); err != nil || got != outcomeNoop {
		t.Errorf("sell after paid_short = %q %v, want noop", got, err)
	}
	stockIntact(t, e)
}

func TestPGReHold(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 1)
	id := reserveLapsed(t, "p1")
	if err := reHold(id, now().Add(time.Hour), ""); !errors.Is(err, errState) {
		t.Fatalf("reHold of a held order = %v, want errState", err)
	}
	if _, err := expireHolds(10); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveOrder(orderFor(t, line("p1", "", 1))); err != nil {
		t.Fatal(err)
	}
	if err := reHold(id, now().Add(time.Hour), ""); !errors.Is(err, errShort) {
		t.Fatalf("reHold without units = %v, want errShort", err)
	}
	seed(t, e, `UPDATE stock SET on_hand = 2`)
	if err := reHold(id, now().Add(time.Hour), ""); err != nil {
		t.Fatalf("reHold = %v", err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'pending' AND hold_state = 'held'`, id); n != 1 {
		t.Error("order is not held again")
	}
	if r := reservedOf(t, e, "p1", ""); r != 2 {
		t.Errorf("reserved = %d, want 2", r)
	}
	stockIntact(t, e)
}

// expire -> stop tracking -> re-hold -> track again must not leave a held
// order whose lines claim units that were never reserved: the sale and the
// expiry would then drive reserved below zero.
func TestPGReHoldUntrackedThenTracked(t *testing.T) {
	for _, path := range []string{"sell", "expire"} {
		t.Run(path, func(t *testing.T) {
			e := openPG(t)
			seedStock(t, e, "p1", "", 5)
			id := reserveLapsed(t, "p1")
			if _, err := expireHolds(10); err != nil {
				t.Fatal(err)
			}
			five := 5
			if res, err := setStock("p1", "", 0, false, &five, "u1"); err != nil || !res.Done {
				t.Fatalf("untrack = %+v %v", res, err)
			}
			if err := reHold(id, now().Add(-time.Minute), ""); err != nil {
				t.Fatalf("reHold = %v", err)
			}
			if res, err := setStock("p1", "", 5, true, &five, "u1"); err != nil || !res.Done {
				t.Fatalf("track = %+v %v", res, err)
			}
			if path == "sell" {
				if got, err := sellOrder(paidIn{OrderID: id, Intent: "pi_1", Amount: 1000, Email: "a@example.org"}); err != nil || got != outcomeSold {
					t.Fatalf("sell = %q %v", got, err)
				}
				if n := count(t, e, `SELECT on_hand FROM stock WHERE product_id = 'p1'`); n != 5 {
					t.Errorf("on_hand = %d, want 5 (nothing was reserved)", n)
				}
			} else if _, err := expireHolds(10); err != nil {
				t.Fatalf("expire = %v", err)
			}
			stockIntact(t, e)
		})
	}
}

// The owner's cancel only applies to the checkout whose session it expired: a
// buyer who opened a new session meanwhile keeps the held order.
func TestPGCancelHeldPinsSession(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	id, err := reserveOrder(orderFor(t, line("p1", "", 2)))
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE orders SET stripe_session_id = 'cs_new' WHERE id = $1`, id)
	if ok, err := cancelHeld(id, "cs_old"); err != nil || ok {
		t.Fatalf("cancel with a stale session = %v %v, want refused", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND status = 'pending' AND hold_state = 'held'`, id); n != 1 {
		t.Error("the order changed")
	}
	if r := reservedOf(t, e, "p1", ""); r != 2 {
		t.Errorf("reserved = %d, want 2", r)
	}
	if ok, err := cancelHeld(id, "cs_new"); err != nil || !ok {
		t.Fatalf("cancel with the live session = %v %v", ok, err)
	}
	if r := reservedOf(t, e, "p1", ""); r != 0 {
		t.Errorf("reserved = %d, want 0", r)
	}
	id2, err := reserveOrder(orderFor(t, line("p1", "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := cancelHeld(id2, ""); err != nil || !ok {
		t.Fatalf("cancel of an order without a session = %v %v", ok, err)
	}
	stockIntact(t, e)
}

// A second payment for a paid order queues one owner mail per payment intent,
// and the claim hands the intent to the composer.
func TestPGSecondPaymentQueuesOneOwnerMail(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 5)
	id, err := reserveOrder(orderFor(t, line("p1", "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	first := paidIn{OrderID: id, Intent: "pi_1", Amount: 1000, Email: "a@example.org", OwnerMail: true}
	if got, err := sellOrder(first); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	o := &orderView{ID: id}
	second := paidIn{OrderID: id, Intent: "pi_2", OwnerMail: true}
	for range 2 {
		if got, err := flagSecondPayment(second, o); err != nil || got != "second_payment" {
			t.Fatalf("second = %q %v", got, err)
		}
	}
	if got, err := flagSecondPayment(first, o); err != nil || got != "ignored" {
		t.Errorf("same intent = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = $2`, id, mailOwnerDoublePaid); n != 1 {
		t.Errorf("double-paid mails = %d, want 1", n)
	}
	seed(t, e, `UPDATE mail_queue SET next_at = now() - interval '1 hour' WHERE kind <> $1`, mailOwnerDoublePaid)
	seed(t, e, `DELETE FROM mail_queue WHERE kind <> $1`, mailOwnerDoublePaid)
	q, err := claimMail()
	if err != nil || q == nil || q.Kind != mailOwnerDoublePaid || q.detail() != "pi_2" {
		t.Errorf("claimed %+v %v", q, err)
	}
}

// An untracked variant (tracked = false) sells past its on_hand without a
// CHECK error: the hold, the sale and the release leave the row alone.
func TestPGUntrackedVariantNeverReserves(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p1', '', 0, 0, false, now())`)
	o := orderFor(t, line("p1", "", 5))
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatalf("reserve on an untracked variant: %v", err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE order_id = $1 AND NOT tracked`, id); n != 1 {
		t.Errorf("untracked lines = %d, want 1", n)
	}
	if n := reservedOf(t, e, "p1", ""); n != 0 {
		t.Errorf("reserved = %d, want 0", n)
	}
	got, err := sellOrder(paidIn{OrderID: id, Intent: "pi_1", Amount: 1000, Email: "a@example.org"})
	if err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT on_hand FROM stock WHERE product_id = 'p1'`); n != 0 {
		t.Errorf("on_hand = %d, want 0", n)
	}
	// A tracked row of the same product is still held and sold as before.
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at) VALUES ('p1', 'a', 3, 0, now())`)
	id2, err := reserveOrder(orderFor(t, line("p1", "", 2), line("p1", "a", 2)))
	if err != nil {
		t.Fatal(err)
	}
	if n := reservedOf(t, e, "p1", "a"); n != 2 {
		t.Errorf("reserved a = %d, want 2", n)
	}
	if ok, err := releaseHold(id2, ""); err != nil || !ok {
		t.Fatalf("release = %v %v", ok, err)
	}
	if n := reservedOf(t, e, "p1", "a"); n != 0 {
		t.Errorf("reserved a after release = %d, want 0", n)
	}
	stockIntact(t, e)
}

func seedContinue(t *testing.T, e *pgEnvT, product, key string) {
	t.Helper()
	seed(t, e, `INSERT INTO variants (product_id, key, option1, oversell) VALUES ($1, $2, $2, 'continue')`, product, key)
}

func continueLine(product, variant string, qty int) holdLine {
	l := line(product, variant, qty)
	l.Oversell = oversellContinue
	return l
}

// ISC-8: 20 parallel carts of a deny and a continue variant. The deny variant
// never oversells, every held order's continue line is either held or
// back-ordered, and the continue variant's units are never over-reserved.
func TestRaceMixedDenyContinue(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "d", 5)
	seedStock(t, e, "p1", "c", 2)
	seedContinue(t, e, "p1", "c")
	orders := make([]newOrder, 20)
	for i := range orders {
		orders[i] = orderFor(t, line("p1", "d", 1), continueLine("p1", "c", 1))
	}
	held, short := raceReserve(t, orders)
	if held != 5 || short != 15 {
		t.Fatalf("held %d, short %d; want 5 and 15", held, short)
	}
	stockIntact(t, e)
	if r := reservedOf(t, e, "p1", "d"); r != 5 {
		t.Errorf("reserved(d) = %d, want 5", r)
	}
	if r := reservedOf(t, e, "p1", "c"); r != 2 {
		t.Errorf("reserved(c) = %d, want 2", r)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE variant_key = 'c' AND tracked AND NOT backordered`); n != 2 {
		t.Errorf("tracked continue lines = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE variant_key = 'c' AND NOT tracked AND backordered`); n != 3 {
		t.Errorf("back-ordered continue lines = %d, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE variant_key = 'd' AND (NOT tracked OR backordered)`); n != 0 {
		t.Errorf("deny lines untracked or back-ordered: %d", n)
	}
}

func TestRaceContinueOnlyAlwaysHolds(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "c", 2)
	seedContinue(t, e, "p1", "c")
	orders := make([]newOrder, 20)
	for i := range orders {
		orders[i] = orderFor(t, continueLine("p1", "c", 1))
	}
	held, short := raceReserve(t, orders)
	if held != 20 || short != 0 {
		t.Fatalf("held %d, short %d; want 20 and 0", held, short)
	}
	stockIntact(t, e)
	if r := reservedOf(t, e, "p1", "c"); r != 2 {
		t.Errorf("reserved(c) = %d, want 2", r)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE backordered`); n != 18 {
		t.Errorf("back-ordered lines = %d, want 18", n)
	}
}

// A continue line without any stock row is back-ordered, and one with an
// untracked row is not: it sells without a limit.
func TestPGContinueWithoutStockRow(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p1', 'u', 0, 0, false, now())`)
	if _, err := reserveOrder(orderFor(t, continueLine("p1", "none", 1), continueLine("p1", "u", 1))); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE variant_key = 'none' AND backordered AND NOT tracked`); n != 1 {
		t.Errorf("no-row line not back-ordered: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE variant_key = 'u' AND NOT backordered AND NOT tracked`); n != 1 {
		t.Errorf("untracked-row line wrong: %d", n)
	}
}

// On a shop that sells untracked by default, a continue line without a stock
// row is unlimited stock, not back-ordered; a tracked row that is short still is.
func TestPGContinueWithoutStockRowUntrackedShop(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "short", 0)
	o := orderFor(t, continueLine("p1", "none", 1), continueLine("p1", "short", 1))
	o.Untracked = true
	if _, err := reserveOrder(o); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE variant_key = 'none' AND NOT backordered AND NOT tracked`); n != 1 {
		t.Errorf("no-row line on an untracked shop: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE variant_key = 'short' AND backordered AND NOT tracked`); n != 1 {
		t.Errorf("short tracked line not back-ordered: %d", n)
	}
}

// A continue line whose stock row was untracked while the hold lapsed is not
// back-ordered by the re-hold.
func TestPGReHoldContinueUntrackedMeanwhile(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "c", 2)
	seedContinue(t, e, "p1", "c")
	id, err := reserveOrder(orderFor(t, continueLine("p1", "c", 2)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := releaseHold(id, ""); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE stock SET tracked = false WHERE product_id = 'p1' AND variant_key = 'c'`)
	if err := reHold(id, now().Add(time.Hour), ""); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE order_id = $1 AND backordered`, id); n != 0 {
		t.Errorf("re-held line of an untracked row back-ordered: %d", n)
	}
}

// A back-ordered continue line stays back-ordered through a re-hold, and one
// that was held and is still covered is held again.
func TestPGReHoldContinue(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "c", 2)
	seedContinue(t, e, "p1", "c")
	id, err := reserveOrder(orderFor(t, continueLine("p1", "c", 2)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := releaseHold(id, ""); err != nil {
		t.Fatal(err)
	}
	// Someone else takes the units meanwhile: the line is back-ordered on re-hold.
	if _, err := reserveOrder(orderFor(t, continueLine("p1", "c", 2))); err != nil {
		t.Fatal(err)
	}
	if err := reHold(id, now().Add(time.Hour), ""); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE order_id = $1 AND backordered AND NOT tracked`, id); n != 1 {
		t.Errorf("re-held line not back-ordered: %d", n)
	}
	if r := reservedOf(t, e, "p1", "c"); r != 2 {
		t.Errorf("reserved = %d, want 2", r)
	}
	stockIntact(t, e)
}

// cardOrder is an order of one unit of product whose card part is part of the
// card cardID.
func cardOrder(t *testing.T, product string, cardID, part int64) newOrder {
	t.Helper()
	o := orderFor(t, line(product, "", 1))
	o.GiftcardID, o.GiftcardTotal = &cardID, part
	return o
}

// cardID is the id of the card with the given code.
func cardID(t *testing.T, e *pgEnvT, code string) int64 {
	t.Helper()
	return count(t, e, `SELECT id FROM gift_cards WHERE code_hash = $1`, giftHash(code))
}

// ISC-3: 10 parallel holds that each need the whole balance of one card make
// exactly one order; the balance is never negative and one spend move exists.
func TestRaceGiftCardOneWinner(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 50)
	seedStaffCard(t, e, "0000000000000001", 5000, "GBP", "")
	id := cardID(t, e, "0000000000000001")
	orders := make([]newOrder, 10)
	for i := range orders {
		orders[i] = cardOrder(t, "p1", id, 5000)
	}
	errs := make([]error, len(orders))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range orders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = reserveOrder(orders[i])
		}()
	}
	close(start)
	wg.Wait()
	held, used := 0, 0
	for i, err := range errs {
		switch {
		case err == nil:
			held++
		case errors.Is(err, errGiftUsed):
			used++
		default:
			t.Errorf("reserve %d: %v", i, err)
		}
	}
	if held != 1 || used != 9 {
		t.Errorf("held = %d, refused = %d, want 1 and 9", held, used)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 0 {
		t.Errorf("balance = %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE giftcard_id = $1 AND giftcard_total = 5000`, id); n != 1 {
		t.Errorf("orders on the card = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves m JOIN orders o ON o.id = m.order_id WHERE m.card_id = $1 AND m.reason = 'spend' AND m.delta = -5000`, id); n != 1 {
		t.Errorf("spend moves = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves`); n != 1 {
		t.Errorf("moves = %d, want 1", n)
	}
	if r := reservedOf(t, e, "p1", ""); r != 1 {
		t.Errorf("reserved = %d, want 1: a refused card holds no stock", r)
	}
	stockIntact(t, e)

	// The hold lapses: the part goes back once, a second run changes nothing.
	seed(t, e, `UPDATE orders SET hold_until = $1::timestamptz WHERE giftcard_id = $2`, stamp(now().Add(-time.Minute)), id)
	if res, err := expireHolds(10); err != nil || res.Count != 1 {
		t.Fatalf("expire = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 5000 {
		t.Errorf("balance after expiry = %d, want 5000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves WHERE reason = 'release' AND delta = 5000`); n != 1 {
		t.Errorf("release moves = %d, want 1", n)
	}
	if res, err := expireHolds(10); err != nil || res.Count != 0 {
		t.Fatalf("second expire = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT balance FROM gift_cards WHERE id = $1`, id); n != 5000 {
		t.Errorf("balance after the second run = %d, want 5000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM gift_card_moves`); n != 2 {
		t.Errorf("moves = %d, want spend and release", n)
	}
}
