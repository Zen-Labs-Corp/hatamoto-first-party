package main

import (
	"testing"
	"time"
)

// Desk-day payment scope (real Postgres): a kind:day product, lot or membership
// pays a day session only; every other one pays a class only.

// seedDaySession inserts one desk-day session two days ahead and returns its id.
func seedDaySession(t *testing.T, e *pgEnvT, capacity int) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20) ON CONFLICT ON CONSTRAINT cb_rooms_name_key DO NOTHING`)
	id := seedSession(t, e, "c1", capacity, time.Now().Add(48*time.Hour).Truncate(time.Minute))
	seed(t, e, `UPDATE cb_sessions SET kind = 'day', class_id = NULL, class_name = 'Desk day' WHERE id = $1`, id)
	return id
}

func noDesk(a bookArgs) bookArgs { a.AllowDesk = false; return a }

func TestDayPackRefusedForClass(t *testing.T) {
	e := openPG(t)
	class := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 3, "", "kind:day")
	if res := mustBook(t, noDesk(args(class, c))); res.Reason != "no_payment" {
		t.Fatalf("%+v, want no_payment", res)
	}
	if n := balance(t, e, c); n != 3 {
		t.Errorf("credits %d, want 3 untouched", n)
	}
}

func TestClassCreditRefusedForDay(t *testing.T) {
	e := openPG(t)
	day := seedDaySession(t, e, 5)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 3, "", "all")
	seedCredits(t, e, c, 3, "", "category:yoga")
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason) VALUES ($1, 5, 'adjust')`, c)
	if res := mustBook(t, noDesk(args(day, c))); res.Reason != "no_payment" {
		t.Fatalf("%+v, want no_payment", res)
	}
}

func TestDayMembershipScope(t *testing.T) {
	e := openPG(t)
	day := seedDaySession(t, e, 5)
	class := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedMembership(t, e, c, 0, "", "all")
	if res := mustBook(t, noDesk(args(day, c))); res.Reason != "no_payment" {
		t.Fatalf("an all-classes membership booked a day: %+v", res)
	}
	d := addCustomer(t, e, true)
	seedMembership(t, e, d, 0, "", "kind:day")
	if res := mustBook(t, noDesk(args(class, d))); res.Reason != "no_payment" {
		t.Fatalf("a day membership booked a class: %+v", res)
	}
	if res := mustBook(t, noDesk(args(day, d))); res.Reason != "booked" || res.Source != "membership" {
		t.Fatalf("a day membership must book a day: %+v", res)
	}
}

func TestDayPackPaysDay(t *testing.T) {
	e := openPG(t)
	day := seedDaySession(t, e, 5)
	c := addCustomer(t, e, true)
	lot := seedCredits(t, e, c, 2, "", "kind:day")
	res := mustBook(t, noDesk(args(day, c)))
	if res.Reason != "booked" || res.Source != "credit" {
		t.Fatalf("%+v", res)
	}
	if n := count(t, e, `SELECT purchase_id FROM cb_bookings WHERE id = $1`, res.BookingID); n != lot {
		t.Errorf("purchase %d, want the day lot %d", n, lot)
	}
	if n := balance(t, e, c); n != 1 {
		t.Errorf("credits %d, want 1", n)
	}
}

func TestCheckoutProductGateDay(t *testing.T) {
	e := openPG(t)
	day := seedDaySession(t, e, 5)
	class := bookFixture(t, e, 5)
	dayProduct := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `UPDATE cb_products SET applies_to = 'kind:day' WHERE id = $1`, dayProduct)
	classProduct := seedSyncedProduct(t, e, "pack", 10000)
	for _, tc := range []struct {
		name          string
		product, sess int64
		want          string
	}{
		{"day product on a class", dayProduct, class, "product"},
		{"class product on a day", classProduct, day, "product"},
		{"day product on a day", dayProduct, day, "ok"},
	} {
		d := addCustomer(t, e, true)
		if res, err := startCheckout(tc.product, d, tc.sess, "", pgSettings()); err != nil || res.Reason != tc.want {
			t.Errorf("%s: %+v %v, want %s", tc.name, res, err, tc.want)
		}
	}
}
