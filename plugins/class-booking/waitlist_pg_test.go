package main

import (
	"net/url"
	"testing"
	"time"
)

func listed(t *testing.T, e *pgEnvT, session, cust int64) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM cb_waitlist WHERE session_id = $1 AND customer_id = $2`, session, cust)
}

// fullSession is a session of capacity 1 that a stranger already booked.
func fullSession(t *testing.T, e *pgEnvT) int64 {
	t.Helper()
	s := bookFixture(t, e, 1)
	seedBooking(t, e, s, "booked", "")
	return s
}

func join(t *testing.T, s, cust int64, st settings) string {
	t.Helper()
	reason, err := joinWaitlist(s, cust, st, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return reason
}

func TestPGJoinNeedsCreditOrMembership(t *testing.T) {
	e := openPG(t)
	s := fullSession(t, e)
	st := defaultSettings() // pay_at_desk is on
	desk := addCustomer(t, e, true)
	if got := join(t, s, desk, st); got != "no_payment" {
		t.Errorf("desk-only customer: %q", got)
	}
	credit := addCustomer(t, e, true)
	seedCredits(t, e, credit, 1, "", "all")
	if got := join(t, s, credit, st); got != "joined" {
		t.Errorf("credit: %q", got)
	}
	member := addCustomer(t, e, true)
	seedMembership(t, e, member, 0, "", "all")
	if got := join(t, s, member, st); got != "joined" {
		t.Errorf("membership: %q", got)
	}
	if got := join(t, s, credit, st); got != "listed" {
		t.Errorf("second join: %q", got)
	}
	noTerms := addCustomer(t, e, false)
	seedCredits(t, e, noTerms, 1, "", "all")
	if got := join(t, s, noTerms, st); got != "terms" {
		t.Errorf("no terms: %q", got)
	}
}

func TestPGJoinOnlyWhenFull(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 2)
	seedBooking(t, e, s, "booked", "")
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	st := defaultSettings()
	if got := join(t, s, c, st); got != "not_full" {
		t.Errorf("a session with a place: %q", got)
	}
	seedBooking(t, e, s, "booked", "")
	if got := join(t, s, c, st); got != "joined" {
		t.Errorf("a full session: %q", got)
	}
	booked := addCustomer(t, e, true)
	seedCredits(t, e, booked, 1, "", "all")
	s2 := bookFixture(t, e, 1)
	if r := mustBook(t, args(s2, booked)); r.Reason != "booked" {
		t.Fatal(r)
	}
	if got := join(t, s2, booked, st); got != "already" {
		t.Errorf("own booking: %q", got)
	}
}

func TestPGJoinCutoff(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	s := seedSession(t, e, "c1", 1, time.Now().Add(90*time.Minute))
	seedBooking(t, e, s, "booked", "")
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	st := defaultSettings() // cutoff 120 minutes
	if got := join(t, s, c, st); got != "closed" {
		t.Errorf("inside the cutoff: %q", got)
	}
	st.WaitlistCutoffMinutes = 60
	if got := join(t, s, c, st); got != "joined" {
		t.Errorf("outside the cutoff: %q", got)
	}
}

func TestPGJoinMax(t *testing.T) {
	e := openPG(t)
	s := fullSession(t, e)
	st := defaultSettings()
	st.WaitlistMax = 2
	var got []string
	for range 3 {
		c := addCustomer(t, e, true)
		seedCredits(t, e, c, 1, "", "all")
		got = append(got, join(t, s, c, st))
	}
	if got[0] != "joined" || got[1] != "joined" || got[2] != "list_full" {
		t.Errorf("answers %v", got)
	}
}

func TestPGJoinQueuesMail(t *testing.T) {
	e := openPG(t)
	s := fullSession(t, e)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	join(t, s, c, defaultSettings())
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue q JOIN cb_waitlist w ON w.id = q.ref_id WHERE q.kind = 'waitlist_joined' AND w.customer_id = $1`, c); n != 1 {
		t.Errorf("%d mail rows", n)
	}
}

func TestPGJoinAndLeaveRoutes(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s := fullSession(t, e)
	id := addCustomer(t, e, true)
	seedCredits(t, e, id, 1, "", "all")
	c := signedIn(t, e, id)
	form := func() url.Values { return url.Values{"session": {itoa(int(s))}} }
	c.post("/waitlist/join", form())
	if listed(t, e, s, id) != 1 {
		t.Fatal("not listed")
	}
	c.post("/waitlist/leave", form())
	if listed(t, e, s, id) != 0 {
		t.Error("still listed")
	}
}

func TestPGPromoteBooksAndDeletes(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s := bookFixture(t, e, 1)
	a := addCustomer(t, e, true)
	seedCredits(t, e, a, 1, "", "all")
	b := addCustomer(t, e, true)
	seedCredits(t, e, b, 1, "", "all")
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	st := defaultSettings()
	if r := mustBook(t, args(s, a)); r.Reason != "booked" {
		t.Fatal(r)
	}
	for _, w := range []int64{b, c} {
		if got := join(t, s, w, st); got != "joined" {
			t.Fatalf("join: %q", got)
		}
	}
	signedIn(t, e, a).post("/cancel", url.Values{"session": {itoa(int(s))}, "late": {"0"}})
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND customer_id = $2 AND status = 'booked' AND source = 'credit'`, s, b); n != 1 {
		t.Fatal("the first waiter was not booked")
	}
	if listed(t, e, s, b) != 0 || listed(t, e, s, c) != 1 {
		t.Error("the booked waiter is still listed or the other one is gone")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue q JOIN cb_bookings k ON k.id = q.ref_id WHERE q.kind = 'waitlist_promoted' AND k.customer_id = $1`, b); n != 1 {
		t.Error("no waitlist_promoted mail row")
	}
	if got := balance(t, e, b); got != 0 {
		t.Errorf("the waiter's balance is %d, want 0", got)
	}
}

func TestPGPromoteSkipsWaiterWithoutCredit(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s := bookFixture(t, e, 2)
	broke := addCustomer(t, e, true) // listed, but has nothing to pay with now
	paying := addCustomer(t, e, true)
	seedCredits(t, e, paying, 1, "", "all")
	seed(t, e, `INSERT INTO cb_waitlist (session_id, customer_id) VALUES ($1, $2), ($1, $3)`, s, broke, paying)
	if got := promoteSession(s, defaultSettings(), 3); got != 1 {
		t.Errorf("promoted %d, want 1", got)
	}
	if listed(t, e, s, broke) != 1 || listed(t, e, s, paying) != 0 {
		t.Error("the waiter without a credit must stay listed and the other be booked")
	}
}

func TestPGPromoteRespectsCutoff(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	s := seedSession(t, e, "c1", 1, time.Now().Add(90*time.Minute))
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	seed(t, e, `INSERT INTO cb_waitlist (session_id, customer_id) VALUES ($1, $2)`, s, c)
	if got := promoteSession(s, defaultSettings(), 3); got != 0 {
		t.Errorf("promoted %d inside the cutoff", got)
	}
	if listed(t, e, s, c) != 1 || count(t, e, `SELECT count(*) FROM cb_bookings`) != 0 {
		t.Error("something changed")
	}
}

func joinWith(t *testing.T, s, cust int64, st settings, att ...string) string {
	t.Helper()
	list := make([]attendee, 0, len(att))
	for i, n := range att {
		list = append(list, attendee{FirstName: n, DOB: "2000-01-0" + itoa(i+1)})
	}
	reason, err := joinWaitlist(s, cust, st, "", nil, list)
	if err != nil {
		t.Fatal(err)
	}
	return reason
}

// TestWaitlistAttendees: a party joins while fewer places than its size are
// free, a promotion skips a party that does not fit whole, and books it later
// with the attendees it joined with.
func TestWaitlistAttendees(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s := bookFixture(t, e, 3)
	st := defaultSettings()
	var held []int64
	for range 3 {
		c := addCustomer(t, e, true)
		seedCredits(t, e, c, 1, "", "all")
		if r := mustBook(t, args(s, c)); r.Reason != "booked" {
			t.Fatal(r)
		}
		held = append(held, c)
	}
	w1 := addCustomer(t, e, true)
	seedCredits(t, e, w1, 2, "", "all")
	w2 := addCustomer(t, e, true)
	seedCredits(t, e, w2, 1, "", "all")
	if got := joinWith(t, s, w1, st, "Ann", "Bob"); got != "joined" {
		t.Fatalf("w1 join: %q", got)
	}
	if got := join(t, s, w2, st); got != "joined" {
		t.Fatalf("w2 join: %q", got)
	}
	signedIn(t, e, held[0]).post("/cancel", url.Values{"session": {itoa(int(s))}, "late": {"0"}})
	if listed(t, e, s, w1) != 1 || listed(t, e, s, w2) != 0 {
		t.Fatal("one free place: the single must be booked and the party stay listed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND customer_id = $2 AND status = 'booked'`, s, w2); n != 1 {
		t.Fatal("w2 not booked")
	}
	signedIn(t, e, held[1]).post("/cancel", url.Values{"session": {itoa(int(s))}, "late": {"0"}})
	signedIn(t, e, held[2]).post("/cancel", url.Values{"session": {itoa(int(s))}, "late": {"0"}})
	if listed(t, e, s, w1) != 0 {
		t.Fatal("the party was not booked once two places were free")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_attendees a JOIN cb_bookings b ON b.id = a.booking_id WHERE b.session_id = $1 AND b.customer_id = $2`, s, w1); n != 2 {
		t.Errorf("%d attendee rows, want 2", n)
	}
	if got := balance(t, e, w1); got != 0 {
		t.Errorf("party balance %d, want 0", got)
	}
}

func TestWaitlistJoinParty(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 3)
	seedBooking(t, e, s, "booked", "")
	seedBooking(t, e, s, "booked", "")
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 3, "", "all")
	st := defaultSettings()
	if got := joinWith(t, s, c, st, "Ann", "Bob"); got != "joined" {
		t.Errorf("2 with 1 free: %q", got)
	}
	d := addCustomer(t, e, true)
	seedCredits(t, e, d, 3, "", "all")
	if got := joinWith(t, s, d, st, "Cy"); got != "not_full" {
		t.Errorf("1 with 1 free: %q", got)
	}
}

func TestWaitlistJoinAge(t *testing.T) {
	e := openPG(t)
	s := fullSession(t, e)
	seed(t, e, `INSERT INTO cb_class_rules (class_id, min_age, max_age) VALUES ('c1', 5, 12)`)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	if got := joinWith(t, s, c, defaultSettings(), "Old"); got != "age" {
		t.Errorf("adult: %q", got)
	}
}
