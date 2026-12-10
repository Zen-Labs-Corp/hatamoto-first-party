package main

import (
	"sync"
	"testing"
	"time"
)

func TestPGCheckoutHoldsSpace(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	before := count(t, e, `SELECT `+spacesLeftExpr+` FROM cb_sessions s WHERE s.id = $1`, s)
	res := mustStart(t, pack, c, s)
	if res.Reason != "ok" || res.PurchaseID == 0 || res.BookingID == 0 || res.Email == "" {
		t.Fatalf("%+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'held' AND source = 'card' AND purchase_id = $2
		AND hold_expires_at BETWEEN now() + interval '34 minutes' AND now() + interval '36 minutes'`, res.BookingID, res.PurchaseID); n != 1 {
		t.Error("the hold is not a held card booking of about 35 minutes")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'pending' AND method = 'stripe' AND amount_cents = 10000
		AND currency = 'EUR' AND credits = 3 AND validity_days = 30`, res.PurchaseID); n != 1 {
		t.Error("the purchase does not carry the snapshot")
	}
	if got := count(t, e, `SELECT `+spacesLeftExpr+` FROM cb_sessions s WHERE s.id = $1`, s); got != before-1 {
		t.Errorf("spaces %d, want %d", got, before-1)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d ledger rows written by a hold", n)
	}
	if n := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, s); n != 1 {
		t.Errorf("claim_seq %d, want 1", n)
	}
	// without a class: no hold, a purchase
	res = mustStart(t, pack, c, 0)
	if res.Reason != "ok" || res.BookingID != 0 || res.PurchaseID == 0 {
		t.Errorf("no class: %+v", res)
	}
}

func TestPGCheckoutOpenReused(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	first := mustStart(t, pack, c, s)
	if first.Reason != "ok" {
		t.Fatal(first)
	}
	// Until a link is stored the hold is not "open": it is the customer's own booking.
	if res := mustStart(t, pack, c, s); res.Reason != "already" {
		t.Errorf("before the link is stored: %+v", res)
	}
	seed(t, e, `UPDATE cb_purchases SET stripe_checkout_id = 'cs_test_1', checkout_url = 'https://checkout.stripe.com/c/pay/cs_test_1',
		checkout_expires_at = now() + interval '30 minutes' WHERE id = $1`, first.PurchaseID)
	res := mustStart(t, pack, c, s)
	if res.Reason != "open" || res.OpenURL != "https://checkout.stripe.com/c/pay/cs_test_1" {
		t.Errorf("second start: %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 1 {
		t.Errorf("%d purchases, want 1", n)
	}
}

func TestPGCheckoutFull(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 1)
	seedBooking(t, e, s, "booked", "")
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	if res := mustStart(t, pack, c, s); res.Reason != "full" {
		t.Errorf("%+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 0 {
		t.Errorf("%d purchases for a full class", n)
	}
}

func TestPGCheckoutTerms(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, false)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	if res := mustStart(t, pack, c, s); res.Reason != "terms" {
		t.Errorf("%+v", res)
	}
	// a purchase without a class needs no terms
	if res := mustStart(t, pack, c, 0); res.Reason != "ok" {
		t.Errorf("no class: %+v", res)
	}
}

func TestPGCheckoutClosedSession(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20) ON CONFLICT ON CONSTRAINT cb_rooms_name_key DO NOTHING`)
	started := seedSession(t, e, "c1", 5, time.Now().Add(-time.Hour).Truncate(time.Minute))
	far := seedSession(t, e, "c1", 5, time.Now().Add(60*24*time.Hour).Truncate(time.Minute))
	cancelled := seedSession(t, e, "c1", 5, time.Now().Add(24*time.Hour).Truncate(time.Minute))
	seed(t, e, `UPDATE cb_sessions SET status = 'cancelled' WHERE id = $1`, cancelled)
	for name, id := range map[string]int64{"started": started, "too far": far, "cancelled": cancelled, "missing": 999999} {
		if res := mustStart(t, pack, c, id); res.Reason != "closed" {
			t.Errorf("%s: %+v", name, res)
		}
	}
}

func TestPGReleasePurchase(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res := mustStart(t, pack, c, s)
	var out struct {
		Released bool `json:"released"`
		Bookings int  `json:"bookings"`
	}
	if err := dbJSON(releasePurchaseSQL, &out, res.PurchaseID); err != nil || !out.Released || out.Bookings != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND hold_expires_at IS NULL`, res.BookingID); n != 1 {
		t.Error("the hold was not released")
	}
	if err := dbJSON(releasePurchaseSQL, &out, res.PurchaseID); err != nil || out.Released {
		t.Errorf("a second release: %+v %v", out, err)
	}
}

// TestRaceCheckoutVsBook: 20 checkouts and 20 credit bookings race for the last
// 3 places of a class. Exactly 3 are given away.
func TestRaceCheckoutVsBook(t *testing.T) {
	e := openPG(t) // installs callHost before any goroutine starts
	const n = 20
	pack := seedSyncedProduct(t, e, "pack", 10000)
	pay := make([]int64, n)
	credit := make([]int64, n)
	for i := range n {
		pay[i] = addCustomer(t, e, true)
		credit[i] = addCustomer(t, e, true)
		seedCredits(t, e, credit[i], 4, "", "all")
	}
	for round := range 4 {
		s := bookFixture(t, e, 5)
		seedBooking(t, e, s, "booked", "")
		seedBooking(t, e, s, "booked", "")
		var mu sync.Mutex
		tally := map[string]int{}
		startTogether(2*n, func(i int) {
			var reason string
			var err error
			if i < n {
				var res checkoutStart
				res, err = startCheckout(pack, pay[i], s, "", pgSettings())
				reason = "pay:" + res.Reason
			} else {
				a := args(s, credit[i-n])
				a.AllowDesk = false
				var res bookResult
				res, err = bookSeat(a)
				reason = "book:" + res.Reason
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("goroutine %d: %v", i, err)
				return
			}
			tally[reason]++
		})
		ok := tally["pay:ok"] + tally["book:booked"]
		if ok != 3 {
			t.Errorf("round %d: %d places given away, want 3 (%v)", round, ok, tally)
		}
		if got := count(t, e, `SELECT `+takenExpr+` FROM cb_sessions s WHERE s.id = $1`, s); got != 5 {
			t.Errorf("round %d: taken %d, want 5", round, got)
		}
		for reason := range tally {
			switch reason {
			case "pay:ok", "pay:full", "book:booked", "book:full", "pay:busy", "book:busy":
			default:
				t.Errorf("round %d: unexpected answer %q (%v)", round, reason, tally)
			}
		}
	}
}

// A product that covers another category must not buy a place in this class,
// whatever the form says.
func TestPGCheckoutRefusesOtherCategory(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	yoga := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `UPDATE cb_products SET applies_to = 'category:yoga' WHERE id = $1`, yoga)
	for _, cat := range []string{"reformer", ""} {
		res, err := startCheckout(yoga, c, s, cat, pgSettings())
		if err != nil || res.Reason != "product" {
			t.Errorf("category %q: %+v %v", cat, res, err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 0 {
		t.Errorf("%d purchases for a refused product", n)
	}
	if res, err := startCheckout(yoga, c, s, "yoga", pgSettings()); err != nil || res.Reason != "ok" {
		t.Errorf("same category: %+v %v", res, err)
	}
	// without a class any product can be bought
	other := addCustomer(t, e, true)
	if res, err := startCheckout(yoga, other, 0, "", pgSettings()); err != nil || res.Reason != "ok" {
		t.Errorf("no class: %+v %v", res, err)
	}
}
