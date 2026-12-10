package main

import (
	"fmt"
	"testing"
	"time"
)

// Pure part: the booking-opens rule is the schedule's.
func TestOpensBeforeMatchesSchedule(t *testing.T) {
	for _, zone := range []string{"UTC", "Europe/Berlin", "America/New_York"} {
		s := defaultSettings()
		s.Loc = time.FixedZone("x", 0)
		if l, err := time.LoadLocation(zone); err == nil {
			s.Loc = l
		}
		s.BookingOpensDays = 14
		// Around the clock changes of 2026 too.
		for _, at := range []time.Time{
			time.Date(2026, 3, 20, 9, 30, 0, 0, s.Loc), time.Date(2026, 10, 20, 23, 59, 0, 0, s.Loc), time.Date(2026, 12, 11, 0, 0, 0, 0, s.Loc),
		} {
			today := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, s.Loc)
			before := opensBefore(s, at)
			for n := 0; n <= s.BookingOpensDays+1; n++ {
				for _, h := range []int{0, 12, 23} {
					start := time.Date(today.Year(), today.Month(), today.Day()+n, h, 0, 0, 0, s.Loc)
					open := start.Before(before)
					want := calendarDays(today, start) < s.BookingOpensDays
					if open != want {
						t.Errorf("%s %v +%dd %dh: open %v, schedule rule %v", zone, at, n, h, open, want)
					}
				}
			}
		}
	}
}

// Fixtures of the booking tests (real Postgres).

var bookEmailSeq int

// addCustomer inserts a customer; withTerms records the acceptance of terms
// version 1.
func addCustomer(t *testing.T, e *pgEnvT, withTerms bool) int64 {
	t.Helper()
	bookEmailSeq++
	seed(t, e, `INSERT INTO cb_customers (email) VALUES ($1)`, fmt.Sprintf("bk%d-%d@example.test", bookEmailSeq, time.Now().UnixNano()))
	id := count(t, e, `SELECT max(id) FROM cb_customers`)
	if withTerms {
		seed(t, e, `INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1, 1)`, id)
	}
	return id
}

// bookFixture seeds room 1 and one session two days ahead.
func bookFixture(t *testing.T, e *pgEnvT, capacity int) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20) ON CONFLICT ON CONSTRAINT cb_rooms_name_key DO NOTHING`)
	return seedSession(t, e, "c1", capacity, time.Now().Add(48*time.Hour).Truncate(time.Minute))
}

// seedProduct inserts a product and returns its id.
func seedProduct(t *testing.T, e *pgEnvT, kind, appliesTo string, allowance int, period string) int64 {
	t.Helper()
	cols, vals := "", ""
	if allowance > 0 {
		cols, vals = ", allowance_count, allowance_period", fmt.Sprintf(", %d, '%s'", allowance, period)
	}
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to`+cols+`) VALUES ('Sample', $1, 1000, 'EUR', $2`+vals+`)`, kind, appliesTo)
	return count(t, e, `SELECT max(id) FROM cb_products`)
}

// seedMembership gives the customer an active membership (allowance 0 means
// unlimited) and returns its id.
func seedMembership(t *testing.T, e *pgEnvT, cust int64, allowance int, period, appliesTo string) int64 {
	t.Helper()
	p := seedProduct(t, e, "membership", appliesTo, allowance, period)
	seed(t, e, `INSERT INTO cb_memberships (customer_id, product_id, stripe_subscription_id) VALUES ($1, $2, $3)`,
		cust, p, fmt.Sprintf("sub_test_%d_%d", cust, time.Now().UnixNano()))
	return count(t, e, `SELECT max(id) FROM cb_memberships`)
}

// seedCredits gives the customer n credits of one new purchase, expiring at
// expires (RFC 3339, "" = never), and returns the purchase id.
func seedCredits(t *testing.T, e *pgEnvT, cust int64, n int, expires, appliesTo string) int64 {
	t.Helper()
	p := seedProduct(t, e, "pack", appliesTo, 0, "")
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at) VALUES ($1, $2, 1000, 'EUR', 'cash', 'paid', now())`, cust, p)
	pu := count(t, e, `SELECT max(id) FROM cb_purchases`)
	if expires == "" {
		seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) VALUES ($1, $2, 'purchase', $3)`, cust, n, pu)
	} else {
		seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, expires_at) VALUES ($1, $2, 'purchase', $3, $4::timestamptz)`, cust, n, pu, expires)
	}
	return pu
}

func args(session, cust int64) bookArgs {
	return bookArgs{Session: session, Customer: cust, AllowDesk: true, TermsVersion: 1, OpensBefore: time.Now().Add(30 * 24 * time.Hour), TZ: "UTC"}
}

func mustBook(t *testing.T, a bookArgs) bookResult {
	t.Helper()
	res, err := bookSeat(a)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func balance(t *testing.T, e *pgEnvT, cust int64) int64 {
	return count(t, e, `SELECT COALESCE(sum(delta), 0) FROM cb_credits WHERE customer_id = $1`, cust)
}

func TestPGBookMembershipFirst(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 3, "", "all")
	m := seedMembership(t, e, c, 0, "", "all")
	res := mustBook(t, args(s, c))
	if res.Reason != "booked" || res.Source != "membership" || res.BookingID == 0 || !res.FirstClass {
		t.Fatalf("%+v", res)
	}
	if got := count(t, e, `SELECT membership_id FROM cb_bookings WHERE id = $1`, res.BookingID); got != m {
		t.Errorf("membership_id %d, want %d", got, m)
	}
	if n := balance(t, e, c); n != 3 {
		t.Errorf("credits %d, a membership booking must not spend one", n)
	}
}

func TestPGBookCreditExpiringFirst(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	later := time.Now().Add(90 * 24 * time.Hour).UTC().Format(time.RFC3339)
	sooner := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	seedCredits(t, e, c, 2, later, "all")
	early := seedCredits(t, e, c, 2, sooner, "all")
	res := mustBook(t, args(s, c))
	if res.Reason != "booked" || res.Source != "credit" {
		t.Fatalf("%+v", res)
	}
	if got := count(t, e, `SELECT purchase_id FROM cb_credits WHERE reason = 'booking' AND delta = -1`); got != early {
		t.Errorf("ledger purchase %d, want %d", got, early)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'booking' AND booking_id = $1 AND expires_at = $2::timestamptz`, res.BookingID, sooner); n != 1 {
		t.Errorf("ledger row does not carry the lot's expiry")
	}
	if got := count(t, e, `SELECT purchase_id FROM cb_bookings WHERE id = $1`, res.BookingID); got != early {
		t.Errorf("booking purchase %d, want %d", got, early)
	}
	if n := balance(t, e, c); n != 3 {
		t.Errorf("balance %d, want 3", n)
	}
}

func TestPGBookExpiredLotNotUsed(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	// Expires before the session starts.
	seedCredits(t, e, c, 2, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339), "all")
	a := args(s, c)
	a.AllowDesk = false
	if res := mustBook(t, a); res.Reason != "no_payment" {
		t.Errorf("%+v", res)
	}
}

func TestPGBookDeskFallback(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	res := mustBook(t, args(s, c))
	if res.Reason != "booked" || res.Source != "desk" {
		t.Fatalf("%+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("a desk booking wrote %d ledger rows", n)
	}
}

func TestPGBookNoPayment(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	a := args(s, c)
	a.AllowDesk = false
	if res := mustBook(t, a); res.Reason != "no_payment" {
		t.Errorf("%+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings`); n != 0 {
		t.Errorf("%d bookings", n)
	}
}

func TestPGBookNeedsTerms(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, false)
	if res := mustBook(t, args(s, c)); res.Reason != "terms" {
		t.Errorf("%+v", res)
	}
	// An acceptance of an older version does not count.
	seed(t, e, `INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1, 1)`, c)
	a := args(s, c)
	a.TermsVersion = 2
	if res := mustBook(t, a); res.Reason != "terms" {
		t.Errorf("version 2: %+v", res)
	}
	if res := mustBook(t, args(s, c)); res.Reason != "booked" {
		t.Errorf("version 1: %+v", res)
	}
}

func TestPGBookAlready(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	if res := mustBook(t, args(s, c)); res.Reason != "booked" {
		t.Fatalf("%+v", res)
	}
	if res := mustBook(t, args(s, c)); res.Reason != "already" {
		t.Errorf("%+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings`); n != 1 {
		t.Errorf("%d bookings", n)
	}
}

func TestPGBookClosed(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	started := seedSession(t, e, "c1", 5, time.Now().Add(-time.Hour))
	cancelled := seedSession(t, e, "c2", 5, time.Now().Add(48*time.Hour))
	seed(t, e, `UPDATE cb_sessions SET status = 'cancelled' WHERE id = $1`, cancelled)
	far := seedSession(t, e, "c3", 5, time.Now().Add(20*24*time.Hour))
	for name, id := range map[string]int64{"started": started, "cancelled": cancelled, "beyond opens_before": far, "missing": 99999} {
		a := args(id, c)
		a.OpensBefore = time.Now().Add(14 * 24 * time.Hour)
		if res := mustBook(t, a); res.Reason != "closed" {
			t.Errorf("%s: %+v", name, res)
		}
	}
	// The cutoff closes a session that is nearer than it.
	near := seedSession(t, e, "c4", 5, time.Now().Add(90*time.Minute))
	a := args(near, c)
	a.CutoffMinutes = 120
	if res := mustBook(t, a); res.Reason != "closed" {
		t.Errorf("cutoff: %+v", res)
	}
	// A customer that is anonymised cannot book.
	gone := addCustomer(t, e, true)
	seed(t, e, `UPDATE cb_customers SET anonymised_at = now() WHERE id = $1`, gone)
	if res := mustBook(t, args(near, gone)); res.Reason != "closed" {
		t.Errorf("anonymised: %+v", res)
	}
}

func TestPGBookFull(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 1)
	seedBooking(t, e, s, "booked", "")
	c := addCustomer(t, e, true)
	if res := mustBook(t, args(s, c)); res.Reason != "full" {
		t.Errorf("%+v", res)
	}
}

func TestPGBookAllowanceMonth(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	c := addCustomer(t, e, true)
	seedMembership(t, e, c, 2, "month", "all")
	seedCredits(t, e, c, 5, "", "all")
	utc := func(y int, m time.Month, d, h, mi int) time.Time { return time.Date(y, m, d, h, mi, 0, 0, time.UTC) }
	s1 := seedSession(t, e, "c1", 5, utc(2099, 4, 10, 9, 0))
	s2 := seedSession(t, e, "c1", 5, utc(2099, 4, 11, 9, 0))
	s3 := seedSession(t, e, "c1", 5, utc(2099, 4, 12, 9, 0))
	// 00:30 on 1 April in Berlin, 23:30 on 31 March in Berlin.
	april := seedSession(t, e, "c1", 5, utc(2099, 3, 31, 22, 30))
	march := seedSession(t, e, "c1", 5, utc(2099, 3, 31, 21, 30))
	book := func(id int64) bookResult {
		a := args(id, c)
		a.TZ = "Europe/Berlin"
		a.OpensBefore = utc(2100, 1, 1, 0, 0)
		return mustBook(t, a)
	}
	for _, id := range []int64{s1, s2} {
		if res := book(id); res.Reason != "booked" || res.Source != "membership" {
			t.Fatalf("%+v", res)
		}
	}
	if res := book(s3); res.Reason != "booked" || res.Source != "credit" {
		t.Errorf("third in the month: %+v", res)
	}
	if res := book(april); res.Source != "credit" {
		t.Errorf("00:30 on 1 April is in April, which is used up: %+v", res)
	}
	if res := book(march); res.Source != "membership" {
		t.Errorf("23:30 on 31 March is in March, which is unused: %+v", res)
	}
}

func TestPGBookAllowanceWeek(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	c := addCustomer(t, e, true)
	seedMembership(t, e, c, 1, "week", "all")
	// 2099-06-08 is a Monday: Monday 09:00 and Sunday 09:00 share a week, the next Monday does not.
	mon := seedSession(t, e, "c1", 5, time.Date(2099, 6, 8, 9, 0, 0, 0, time.UTC))
	sun := seedSession(t, e, "c1", 5, time.Date(2099, 6, 14, 9, 0, 0, 0, time.UTC))
	next := seedSession(t, e, "c1", 5, time.Date(2099, 6, 15, 9, 0, 0, 0, time.UTC))
	var got []string
	for _, id := range []int64{mon, sun, next} {
		a := args(id, c)
		a.OpensBefore = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
		got = append(got, mustBook(t, a).Source)
	}
	if fmt.Sprint(got) != "[membership desk membership]" {
		t.Errorf("sources %v", got)
	}
}

func TestPGBookCategoryLot(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "category:yoga")
	a := args(s, c)
	a.AllowDesk = false
	if res := mustBook(t, a); res.Reason != "no_payment" {
		t.Errorf("no category: %+v", res)
	}
	a.Category = "pilates"
	if res := mustBook(t, a); res.Reason != "no_payment" {
		t.Errorf("other category: %+v", res)
	}
	a.Category = "yoga"
	if res := mustBook(t, a); res.Reason != "booked" || res.Source != "credit" {
		t.Errorf("yoga: %+v", res)
	}
}

func TestPGBookChangedExpect(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	a := args(s, c)
	a.Expect = "desk"
	if res := mustBook(t, a); res.Reason != "changed" {
		t.Errorf("%+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings`); n != 0 {
		t.Errorf("%d bookings", n)
	}
	a.Expect = "credit"
	if res := mustBook(t, a); res.Reason != "booked" {
		t.Errorf("%+v", res)
	}
}

func TestPGFirstClassFlag(t *testing.T) {
	e := openPG(t)
	s1 := bookFixture(t, e, 5)
	s2 := seedSession(t, e, "c2", 5, time.Now().Add(72*time.Hour))
	c := addCustomer(t, e, true)
	if res := mustBook(t, args(s1, c)); !res.FirstClass {
		t.Errorf("first: %+v", res)
	}
	if res := mustBook(t, args(s2, c)); res.Reason != "booked" || res.FirstClass {
		t.Errorf("second: %+v", res)
	}
}

func TestPGBookQueuesBookedMail(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	res := mustBook(t, args(s, c))
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked' AND ref_id = $1`, res.BookingID); n != 1 {
		t.Errorf("%d booked mail rows", n)
	}
}

func TestPGClassCategory(t *testing.T) {
	e := openPG(t)
	bh := withBookHost(t)
	bh.categories["c1"] = "yoga"
	if got := classCategory("c1"); got != "yoga" {
		t.Errorf("got %q", got)
	}
	if got := classCategory("unknown"); got != "" {
		t.Errorf("unknown class: %q", got)
	}
	_ = e
}

func TestPGBookStoresTheDeskProduct(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	intro := seedProduct(t, e, "intro", "all", 0, "")
	c := addCustomer(t, e, true)
	a := args(s, c)
	a.DeskProduct = intro
	res := mustBook(t, a)
	if res.Reason != "booked" || res.Source != "desk" {
		t.Fatalf("%+v", res)
	}
	if got := count(t, e, `SELECT desk_product_id FROM cb_bookings WHERE id = $1`, res.BookingID); got != intro {
		t.Errorf("desk_product_id %d, want %d", got, intro)
	}
	// A booking that is not a desk booking keeps no product.
	other := addCustomer(t, e, true)
	seedCredits(t, e, other, 1, "", "all")
	a = args(s, other)
	a.DeskProduct = intro
	res = mustBook(t, a)
	if res.Source != "credit" {
		t.Fatalf("%+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND desk_product_id IS NULL`, res.BookingID); n != 1 {
		t.Error("a credit booking stored a desk product")
	}
}
