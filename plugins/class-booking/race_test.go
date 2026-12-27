package main

import (
	"net/url"
	"sync"
	"testing"
	"time"
)

// startTogether runs f(i) for i in 0..n-1 in goroutines released at once.
func startTogether(n int, f func(i int)) {
	var ready, wg sync.WaitGroup
	start := make(chan struct{})
	ready.Add(n)
	wg.Add(n)
	for i := range n {
		go func() {
			defer wg.Done()
			ready.Done()
			<-start
			f(i)
		}()
	}
	ready.Wait()
	close(start)
	wg.Wait()
}

// lastSpotRounds is how many sessions TestRaceLastSpot races for: a lost race
// needs two statements to overlap in the last place only, which one round
// rarely does.
const lastSpotRounds = 12

// TestRaceLastSpot: 50 customers book the last place of a session at once.
// Exactly one gets it, the others are told the class is full. It repeats for
// several sessions.
func TestRaceLastSpot(t *testing.T) {
	e := openPG(t) // installs callHost before any goroutine starts
	const n = 50
	custs := make([]int64, n)
	for i := range custs {
		custs[i] = addCustomer(t, e, true)
		seedCredits(t, e, custs[i], lastSpotRounds, "", "all")
	}
	for round := range lastSpotRounds {
		s := bookFixture(t, e, 12)
		for range 11 {
			seedBooking(t, e, s, "booked", "")
		}
		var mu sync.Mutex
		tally := map[string]int{}
		startTogether(n, func(i int) {
			a := args(s, custs[i])
			a.AllowDesk = false
			res, err := bookSeat(a)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("customer %d: %v", i, err)
				tally["error"]++
				return
			}
			tally[res.Reason]++
		})
		if tally["booked"] != 1 || tally["full"] != n-1 || len(tally) != 2 {
			t.Errorf("round %d: tally %v, want 1 booked and %d full", round, tally, n-1)
		}
		if got := count(t, e, `SELECT `+takenExpr+` FROM cb_sessions s WHERE s.id = $1`, s); got != 12 {
			t.Errorf("round %d: taken %d, want 12", round, got)
		}
		if got := count(t, e, `SELECT count(*) FROM cb_credits c JOIN cb_bookings b ON b.id = c.booking_id WHERE c.reason = 'booking' AND b.session_id = $1`, s); got != 1 {
			t.Errorf("round %d: %d booking ledger rows, want 1", round, got)
		}
	}
	if got := count(t, e, `SELECT min(bal) FROM (SELECT sum(delta) AS bal FROM cb_credits GROUP BY customer_id) x`); got < 0 {
		t.Errorf("a credit balance went to %d", got)
	}
}

// attendeesRounds is how many sessions TestRaceAttendees races for.
const attendeesRounds = 6

// TestRaceAttendees: 20 customers book 1 to 3 attendees each on a session of 5
// places at once. The places are never over-taken, every booked booking holds
// exactly its attendees, a refused one holds none, and the credit ledger
// matches the places given.
func TestRaceAttendees(t *testing.T) {
	e := openPG(t)
	const n = 20
	custs := make([]int64, n)
	for i := range custs {
		custs[i] = addCustomer(t, e, true)
		seedCredits(t, e, custs[i], 3*attendeesRounds, "", "all")
	}
	for round := range attendeesRounds {
		s := bookFixture(t, e, 5)
		var mu sync.Mutex
		tally := map[string]int{}
		startTogether(n, func(i int) {
			a := args(s, custs[i])
			a.AllowDesk = false
			a.Attendees = attendeesN(1 + (i+round)%3)
			res, err := bookSeat(a)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("customer %d: %v", i, err)
				tally["error"]++
				return
			}
			tally[res.Reason]++
		})
		for reason := range tally {
			if reason != "booked" && reason != "full" && reason != "places" {
				t.Errorf("round %d: tally %v has %q", round, tally, reason)
			}
		}
		taken := count(t, e, `SELECT `+takenExpr+` FROM cb_sessions s WHERE s.id = $1`, s)
		if taken > 5 || taken < 3 {
			t.Errorf("round %d: taken %d on 5 places (tally %v)", round, taken, tally)
		}
		if got := count(t, e, `SELECT COALESCE(sum(attendee_count), 0) FROM cb_bookings WHERE session_id = $1 AND status = 'booked'`, s); got != taken {
			t.Errorf("round %d: booked attendee_count %d, taken %d", round, got, taken)
		}
		if got := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1`, s); got != int64(tally["booked"]) {
			t.Errorf("round %d: %d bookings, %d booked answers", round, got, tally["booked"])
		}
		if got := count(t, e, `SELECT count(*) FROM cb_bookings b WHERE b.session_id = $1 AND b.attendee_count <> (SELECT count(*) FROM cb_attendees a WHERE a.booking_id = b.id)`, s); got != 0 {
			t.Errorf("round %d: %d bookings whose attendee rows differ from attendee_count", round, got)
		}
		if got := count(t, e, `SELECT count(*) FROM cb_attendees a WHERE NOT EXISTS (SELECT 1 FROM cb_bookings b WHERE b.id = a.booking_id AND b.status = 'booked')`); got != 0 {
			t.Errorf("round %d: %d attendee rows of no booked booking", round, got)
		}
		if got := count(t, e, `SELECT COALESCE(-sum(c.delta), 0) FROM cb_credits c JOIN cb_bookings b ON b.id = c.booking_id WHERE c.reason = 'booking' AND b.session_id = $1`, s); got != taken {
			t.Errorf("round %d: ledger spent %d, places taken %d", round, got, taken)
		}
	}
	if got := count(t, e, `SELECT min(bal) FROM (SELECT sum(delta) AS bal FROM cb_credits GROUP BY customer_id) x`); got < 0 {
		t.Errorf("a credit balance went to %d", got)
	}
}

// TestRaceOneCreditTwoSessions: one customer with one credit books two
// sessions at once. The credit is spent once.
func TestRaceOneCreditTwoSessions(t *testing.T) {
	e := openPG(t)
	s1 := bookFixture(t, e, 5)
	s2 := seedSession(t, e, "c2", 5, time.Now().Add(72*time.Hour))
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	var mu sync.Mutex
	tally := map[string]int{}
	startTogether(20, func(i int) {
		a := args([]int64{s1, s2}[i%2], c)
		a.AllowDesk = false
		res, err := bookSeat(a)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			t.Errorf("goroutine %d: %v", i, err)
			return
		}
		tally[res.Reason]++
	})
	if tally["booked"] != 1 {
		t.Errorf("tally %v, want exactly one booked", tally)
	}
	for reason := range tally {
		if reason != "booked" && reason != "no_payment" && reason != "already" {
			t.Errorf("unexpected answer %q (%v)", reason, tally)
		}
	}
	if got := count(t, e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'booked'`, c); got != 1 {
		t.Errorf("%d bookings, want 1", got)
	}
	if got := balance(t, e, c); got != 0 {
		t.Errorf("credit balance %d, want 0", got)
	}
}

// TestRacePromotion: a cancel, the promotion of the waitlist and direct
// bookings fight for the one place that frees up. Exactly one of them gets it,
// the capacity holds and no balance goes below zero. Every contender tries
// several times, so some attempts land right after the cancel commits.
func TestRacePromotion(t *testing.T) {
	e := openPG(t) // installs callHost before any goroutine starts
	withBookHost(t)
	st := defaultSettings()
	for round := range promotionRounds {
		s := bookFixture(t, e, 1)
		person := func() int64 {
			c := addCustomer(t, e, true)
			seedCredits(t, e, c, 1, "", "all")
			return c
		}
		a := person()
		waiters := []int64{person(), person(), person()}
		direct := []int64{person(), person(), person(), person()}
		if res := mustBook(t, args(s, a)); res.Reason != "booked" {
			t.Fatalf("round %d: a: %+v", round, res)
		}
		for _, w := range waiters {
			seed(t, e, `INSERT INTO cb_waitlist (session_id, customer_id) VALUES ($1, $2)`, s, w)
		}
		cancelA := signedIn(t, e, a)
		startTogether(1+4+len(direct), func(i int) {
			switch {
			case i == 0:
				cancelA.post("/cancel", url.Values{"session": {itoa(int(s))}, "late": {"0"}})
			case i <= 4:
				for range 3 {
					promoteSession(s, st, 3)
				}
			default:
				for range 3 {
					ba := args(s, direct[i-5])
					ba.AllowDesk = false
					if _, err := bookSeat(ba); err != nil {
						t.Errorf("round %d: direct booking: %v", round, err)
					}
				}
			}
		})
		everyone := append(append([]int64{a}, waiters...), direct...)
		active := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND status IN ('held', 'booked')`, s)
		if active != 1 {
			t.Errorf("round %d: %d active bookings, want exactly 1", round, active)
		}
		if got := count(t, e, `SELECT `+takenExpr+` FROM cb_sessions s WHERE s.id = $1`, s); got > 1 {
			t.Errorf("round %d: taken %d, capacity 1", round, got)
		}
		for _, w := range waiters {
			booked := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND customer_id = $2 AND status = 'booked'`, s, w)
			if booked == 1 && listed(t, e, s, w) != 0 {
				t.Errorf("round %d: a promoted waiter is still listed", round)
			}
			if booked == 0 && listed(t, e, s, w) != 1 {
				t.Errorf("round %d: a waiter that was not booked left the list", round)
			}
		}
		for _, c := range everyone {
			if got := balance(t, e, c); got < 0 || got > 1 {
				t.Errorf("round %d: customer %d has balance %d, want 0 or 1", round, c, got)
			}
		}
		if spent := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'booking' AND booking_id IN (SELECT id FROM cb_bookings WHERE session_id = $1 AND status = 'booked')`, s); spent != 1 {
			t.Errorf("round %d: %d credits spent for live bookings, want 1", round, spent)
		}
	}
}

// promotionRounds repeats TestRacePromotion for fresh sessions.
const promotionRounds = 15

// walkinArgs is a walk-in of the customer by the editor.
func walkinArgs(session, cust int64) bookArgs {
	a := args(session, cust)
	a.Desk, a.ActorRole, a.ActorID = true, "editor", "u-editor"
	return a
}

// TestRaceWalkinLastSpot (ISC-4): ten walk-ins and ten online bookings fight
// for the last place of a session, for several sessions. Exactly one gets it.
func TestRaceWalkinLastSpot(t *testing.T) {
	e := openPG(t) // installs callHost before any goroutine starts
	const n = 10
	walkers, online := make([]int64, n), make([]int64, n)
	for i := range n {
		walkers[i] = addCustomer(t, e, true)
		online[i] = addCustomer(t, e, true)
		seedCredits(t, e, online[i], lastSpotRounds, "", "all")
	}
	for round := range lastSpotRounds {
		s := bookFixture(t, e, 12)
		for range 11 {
			seedBooking(t, e, s, "booked", "")
		}
		var mu sync.Mutex
		tally := map[string]int{}
		startTogether(2*n, func(i int) {
			var a bookArgs
			if i < n {
				a = walkinArgs(s, walkers[i])
			} else {
				a = args(s, online[i-n])
				a.AllowDesk = false
			}
			res, err := bookSeat(a)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("contender %d: %v", i, err)
				tally["error"]++
				return
			}
			tally[res.Reason]++
		})
		if tally["booked"] != 1 || tally["full"] != 2*n-1 || len(tally) != 2 {
			t.Errorf("round %d: tally %v, want 1 booked and %d full", round, tally, 2*n-1)
		}
		if got := count(t, e, `SELECT `+takenExpr+` FROM cb_sessions s WHERE s.id = $1`, s); got != 12 {
			t.Errorf("round %d: taken %d, want 12", round, got)
		}
		if got := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'walkin'`); got > int64(round+1) {
			t.Errorf("round %d: %d walk-in audit rows", round, got)
		}
	}
}

// TestRaceAddAnywayVsOnline: the owner adds one more person over capacity
// while ten customers book the one place that is left. The online bookings
// never exceed the capacity; the total is at most one over.
func TestRaceAddAnywayVsOnline(t *testing.T) {
	e := openPG(t)
	const n = 10
	guest := addCustomer(t, e, true)
	online := make([]int64, n)
	for i := range online {
		online[i] = addCustomer(t, e, true)
		seedCredits(t, e, online[i], 1, "", "all")
	}
	s := bookFixture(t, e, 5)
	for range 4 {
		seedBooking(t, e, s, "booked", "")
	}
	var mu sync.Mutex
	tally := map[string]int{}
	var owner string
	startTogether(n+1, func(i int) {
		var a bookArgs
		if i == n {
			a = walkinArgs(s, guest)
			a.AddAnyway, a.ActorRole, a.ActorID = true, "owner", "u-owner"
		} else {
			a = args(s, online[i])
			a.AllowDesk = false
		}
		res, err := bookSeat(a)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			t.Errorf("contender %d: %v", i, err)
			return
		}
		if i == n {
			owner = res.Reason
		} else {
			tally[res.Reason]++
		}
	})
	if tally["booked"] > 1 {
		t.Errorf("%d online bookings for one place: %v", tally["booked"], tally)
	}
	if owner != "booked" {
		t.Errorf("the owner's add anyway answered %q", owner)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND status = 'booked'`, s); got < 5 || got > 6 {
		t.Errorf("%d booked, want 5 or 6", got)
	}
}
