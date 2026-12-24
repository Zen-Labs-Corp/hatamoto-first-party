package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one. They prove what the fake host cannot: the discount use
// is guarded by the hold statement itself.

const hashA = "a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1"

var hashB = strings.Repeat("b", 64)

// seedDiscount inserts a 10 percent code and returns its id.
func seedDiscount(t *testing.T, e *pgEnvT, maxUses int, oncePerEmail bool) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO discounts (code, type, value, max_uses, once_per_email, created_at, updated_at)
VALUES ('SPRING10', 'percent', 1000, $1, $2, now(), now())`, maxUses, oncePerEmail)
	return count(t, e, `SELECT id FROM discounts WHERE code = 'SPRING10'`)
}

func discountOrder(t *testing.T, did int64, hash string) newOrder {
	t.Helper()
	o := orderFor(t, line("p1", "", 1))
	o.DiscountID, o.DiscountCode, o.DiscountTotal, o.CheckoutEmail, o.EmailHash = &did, "SPRING10", 100, "buyer@example.org", hash
	o.Lines[0].Discount = 100
	return o
}

func usesOf(t *testing.T, e *pgEnvT, did int64) int64 {
	t.Helper()
	return count(t, e, `SELECT uses FROM discounts WHERE id = $1`, did)
}

func useRows(t *testing.T, e *pgEnvT, did int64) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM discount_uses WHERE discount_id = $1`, did)
}

// ISC-6: 20 parallel holds on a one-use code give exactly one order; the 19
// others leave their stock, orders and lines untouched.
func TestDiscountUsesRace(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 100)
	did := seedDiscount(t, e, 1, false)
	orders := make([]newOrder, 20)
	for i := range orders {
		orders[i] = discountOrder(t, did, "")
	}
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
	won, refused := 0, 0
	for i, err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, errDiscountUsed):
			refused++
		default:
			t.Errorf("reserve %d: %v", i, err)
		}
	}
	if won != 1 || refused != 19 {
		t.Fatalf("won %d refused %d, want 1 and 19", won, refused)
	}
	if n := usesOf(t, e, did); n != 1 {
		t.Errorf("uses = %d, want 1", n)
	}
	if n := useRows(t, e, did); n != 1 {
		t.Errorf("discount_uses rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM orders`); n != 1 {
		t.Errorf("orders = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM order_lines WHERE discount = 100`); n != 1 {
		t.Errorf("discounted lines = %d, want 1", n)
	}
	if r := reservedOf(t, e, "p1", ""); r != 1 {
		t.Errorf("reserved = %d, want the one winner's 1", r)
	}
	stockIntact(t, e)
}

// ISC-7: a released hold gives the use back, a re-hold takes it again, and a
// refused re-hold changes nothing.
func TestDiscountUseReleaseAndReHold(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 10)
	did := seedDiscount(t, e, 1, false)
	id, err := reserveOrder(discountOrder(t, did, ""))
	if err != nil {
		t.Fatal(err)
	}
	if usesOf(t, e, did) != 1 || useRows(t, e, did) != 1 {
		t.Fatalf("after hold: uses %d rows %d", usesOf(t, e, did), useRows(t, e, did))
	}
	if _, err := reserveOrder(discountOrder(t, did, "")); !errors.Is(err, errDiscountUsed) {
		t.Fatalf("second hold = %v, want errDiscountUsed", err)
	}
	if released, err := releaseHold(id, ""); err != nil || !released {
		t.Fatalf("release = %v %v", released, err)
	}
	if usesOf(t, e, did) != 0 || useRows(t, e, did) != 0 {
		t.Errorf("after release: uses %d rows %d, want 0 0", usesOf(t, e, did), useRows(t, e, did))
	}
	if r := reservedOf(t, e, "p1", ""); r != 0 {
		t.Errorf("reserved = %d after release", r)
	}
	// Another buyer takes the freed use: the re-hold of the first is refused and changes nothing.
	other, err := reserveOrder(discountOrder(t, did, ""))
	if err != nil {
		t.Fatalf("hold of the freed use = %v", err)
	}
	if err := reHold(id, now().Add(time.Hour), ""); !errors.Is(err, errDiscountUsed) {
		t.Fatalf("reHold of a used-up discount = %v, want errDiscountUsed", err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND hold_state = 'released'`, id); n != 1 {
		t.Error("a refused reHold changed the order")
	}
	if r := reservedOf(t, e, "p1", ""); r != 1 {
		t.Errorf("reserved = %d, want only the other order's 1", r)
	}
	if usesOf(t, e, did) != 1 || useRows(t, e, did) != 1 {
		t.Errorf("uses %d rows %d, want 1 1", usesOf(t, e, did), useRows(t, e, did))
	}
	// Free it again: now the first order may take its use back.
	if _, err := releaseHold(other, ""); err != nil {
		t.Fatal(err)
	}
	if err := reHold(id, now().Add(time.Hour), ""); err != nil {
		t.Fatalf("reHold = %v", err)
	}
	if usesOf(t, e, did) != 1 || useRows(t, e, did) != 1 {
		t.Errorf("after reHold: uses %d rows %d, want 1 1", usesOf(t, e, did), useRows(t, e, did))
	}
	stockIntact(t, e)
}

// Every release path gives the use back: cart re-checkout, expiry and cancel.
func TestDiscountUseReleasePaths(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 10)
	did := seedDiscount(t, e, 0, false)
	hold := func() (int64, newOrder) {
		o := discountOrder(t, did, "")
		id, err := reserveOrder(o)
		if err != nil {
			t.Fatal(err)
		}
		return id, o
	}
	_, o := hold()
	if _, err := releaseCartPending(o.CartID); err != nil {
		t.Fatal(err)
	}
	if usesOf(t, e, did) != 0 {
		t.Errorf("releaseCartPending: uses = %d", usesOf(t, e, did))
	}
	lapsed := discountOrder(t, did, "")
	lapsed.HoldUntil = now().Add(-time.Minute)
	if _, err := reserveOrder(lapsed); err != nil {
		t.Fatal(err)
	}
	if got, err := expireHolds(10); err != nil || got.Count != 1 {
		t.Fatalf("expire = %+v %v", got, err)
	}
	if usesOf(t, e, did) != 0 || useRows(t, e, did) != 0 {
		t.Errorf("expireHolds: uses %d rows %d", usesOf(t, e, did), useRows(t, e, did))
	}
	id, _ := hold()
	if done, err := cancelHeld(id, ""); err != nil || !done {
		t.Fatalf("cancelHeld = %v %v", done, err)
	}
	if usesOf(t, e, did) != 0 || useRows(t, e, did) != 0 {
		t.Errorf("cancelHeld: uses %d rows %d", usesOf(t, e, did), useRows(t, e, did))
	}
}

// A paid order keeps its use; a late payment (hold lapsed, use freed) takes it
// again even past max_uses, because the money is already taken (plan D3).
func TestDiscountUseSale(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 10)
	did := seedDiscount(t, e, 1, false)
	live, err := reserveOrder(discountOrder(t, did, ""))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := sellOrder(paidIn{OrderID: live, Amount: 900, Email: "a@example.org"}); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if usesOf(t, e, did) != 1 || useRows(t, e, did) != 1 {
		t.Errorf("a paid order: uses %d rows %d, want 1 1", usesOf(t, e, did), useRows(t, e, did))
	}

	// A second discount of the same kind: its hold lapses, another buyer takes the freed use, then the late payment lands.
	did2 := seedDiscountCode(t, e, "LATE10", 1)
	lapsed := discountOrder(t, did2, "")
	lapsed.HoldUntil = now().Add(-time.Minute)
	late, err := reserveOrder(lapsed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expireHolds(10); err != nil {
		t.Fatal(err)
	}
	if usesOf(t, e, did2) != 0 {
		t.Fatalf("uses = %d after expiry", usesOf(t, e, did2))
	}
	if _, err := reserveOrder(discountOrder(t, did2, "")); err != nil {
		t.Fatalf("another buyer takes the freed use: %v", err)
	}
	if got, err := sellOrder(paidIn{OrderID: late, Amount: 900, Email: "b@example.org"}); err != nil || got != outcomeLateSold {
		t.Fatalf("late sell = %q %v", got, err)
	}
	if n := usesOf(t, e, did2); n != 2 {
		t.Errorf("uses = %d, want 2 (past max_uses 1)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM discount_uses WHERE order_id = $1`, late); n != 1 {
		t.Errorf("the late order's use rows = %d, want 1", n)
	}
	stockIntact(t, e)
}

func seedDiscountCode(t *testing.T, e *pgEnvT, code string, maxUses int) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO discounts (code, type, value, max_uses, created_at, updated_at) VALUES ($1, 'percent', 1000, $2, now(), now())`, code, maxUses)
	return count(t, e, `SELECT id FROM discounts WHERE code = $1`, code)
}

// A payment for units that are gone still books the use.
func TestDiscountUsePaidShort(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 1)
	did := seedDiscount(t, e, 1, false)
	lapsed := discountOrder(t, did, "")
	lapsed.HoldUntil = now().Add(-time.Minute)
	id, err := reserveOrder(lapsed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expireHolds(10); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE stock SET on_hand = 0`)
	p := paidIn{OrderID: id, Amount: 900, Email: "a@example.org"}
	if _, err := sellOrder(p); !errors.Is(err, errShort) {
		t.Fatalf("sell = %v, want errShort", err)
	}
	if usesOf(t, e, did) != 0 {
		t.Fatalf("a refused sale changed uses to %d", usesOf(t, e, did))
	}
	if ok, err := markPaidShort(p); err != nil || !ok {
		t.Fatalf("markPaidShort = %v %v", ok, err)
	}
	if usesOf(t, e, did) != 1 || useRows(t, e, did) != 1 {
		t.Errorf("paid_short: uses %d rows %d, want 1 1", usesOf(t, e, did), useRows(t, e, did))
	}
}

// once_per_email: the second hold with the same hash is refused whole.
func TestDiscountOncePerEmail(t *testing.T) {
	e := openPG(t)
	seedStock(t, e, "p1", "", 10)
	did := seedDiscount(t, e, 0, true)
	first, err := reserveOrder(discountOrder(t, did, hashA))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reserveOrder(discountOrder(t, did, hashA)); !errors.Is(err, errDiscountUsed) {
		t.Fatalf("same email = %v, want errDiscountUsed", err)
	}
	if r := reservedOf(t, e, "p1", ""); r != 1 {
		t.Errorf("reserved = %d, want 1: the refused hold wrote stock", r)
	}
	if n := usesOf(t, e, did); n != 1 {
		t.Errorf("uses = %d, want 1: the refused hold counted", n)
	}
	if _, err := reserveOrder(discountOrder(t, did, hashB)); err != nil {
		t.Fatalf("another email = %v", err)
	}
	// Once the first hold is released its email may use the code again.
	if _, err := releaseHold(first, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveOrder(discountOrder(t, did, hashA)); err != nil {
		t.Fatalf("after release = %v", err)
	}
	stockIntact(t, e)
}

// A hold that stock cannot cover must not take the use.
func TestDiscountUseNotTakenWhenStockIsShort(t *testing.T) {
	e := openPG(t)
	did := seedDiscount(t, e, 5, false)
	// No stock row for p1 and untracked sales off: the statement writes nothing.
	if _, err := reserveOrder(discountOrder(t, did, "")); !errors.Is(err, errShort) {
		t.Fatalf("reserve = %v, want errShort", err)
	}
	if n := usesOf(t, e, did); n != 0 {
		t.Errorf("uses = %d, want 0", n)
	}
	seedStock(t, e, "p1", "", 1)
	o := discountOrder(t, did, "")
	o.Lines[0].Qty = 2
	if _, err := reserveOrder(o); !errors.Is(err, errShort) {
		t.Fatalf("over-reserve = %v, want errShort", err)
	}
	if n := usesOf(t, e, did); n != 0 {
		t.Errorf("uses = %d after a short hold, want 0", n)
	}
}

func TestLoadDiscountsAccessScopePostgres(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO discounts (title, type, value, access_level, access_tiers, created_at, updated_at)
VALUES ('Members', 'percent', 1000, 'members', '["friends"]', now(), now())`)
	autos, _, _, err := loadDiscounts("", time.Now())
	if err != nil || len(autos) != 1 || autos[0].AccessLevel != "members" || len(autos[0].AccessTiers) != 1 || autos[0].AccessTiers[0] != "friends" {
		t.Errorf("autos = %+v, err %v", autos, err)
	}
}
