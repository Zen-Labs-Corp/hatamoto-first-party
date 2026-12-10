package main

import (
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
