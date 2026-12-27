package main

import (
	"sync"
	"testing"
)

// raceDays is how many one-desk days the races use: a lost race needs two
// statements to overlap in the last desk only, which one round rarely does.
const raceDays = 8

// TestDaysRaceLastDesk: 50 customers hold the last desk of a day at once.
// Exactly one gets it, the others are told it is full.
func TestDaysRaceLastDesk(t *testing.T) {
	e := openPG(t) // installs callHost before any goroutine starts
	const n = 50
	d := seedDeskDays(t, e, raceDays, 1)
	custs := make([]int64, n)
	for i := range custs {
		custs[i] = addCustomer(t, e, true)
	}
	for round := range raceDays {
		var mu sync.Mutex
		tally := map[string]int{}
		startTogether(n, func(i int) {
			res, err := holdDays(custs[i], d.dates[round:round+1], pgSettings())
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("customer %d: %v", i, err)
				return
			}
			tally[res.Reason]++
		})
		if tally["ok"] != 1 || tally["full"] != n-1 {
			t.Errorf("round %d: %v, want 1 ok and %d full", round, tally, n-1)
		}
		if got := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND status = 'held'`, d.sessions[round]); got != 1 {
			t.Errorf("round %d: %d held, want 1", round, got)
		}
	}
}

// TestDaysHoldAllOrNothing: a hold of two days where the second is full holds
// nothing: no booking, no purchase, the first day keeps its desks.
func TestDaysHoldAllOrNothing(t *testing.T) {
	e := openPG(t)
	d := seedDeskDays(t, e, 2, 1)
	seedBooking(t, e, d.sessions[1], "booked", "")
	before := count(t, e, `SELECT `+spacesLeftExpr+` FROM cb_sessions s WHERE s.id = $1`, d.sessions[0])
	c := addCustomer(t, e, true)
	res := mustHold(t, c, d.dates)
	if res.Reason != "full" || len(res.Full) != 1 {
		t.Fatalf("%+v, want full on one date", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1`, c); n != 0 {
		t.Errorf("%d bookings written", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 0 {
		t.Errorf("%d purchases written", n)
	}
	if after := count(t, e, `SELECT `+spacesLeftExpr+` FROM cb_sessions s WHERE s.id = $1`, d.sessions[0]); after != before {
		t.Errorf("spaces left %d, was %d", after, before)
	}
}

// TestDaysRaceOverlapping: customers hold the same two one-desk days, half of
// them naming the dates the other way round. No error (no deadlock), one
// winner, and every purchase has both bookings.
func TestDaysRaceOverlapping(t *testing.T) {
	e := openPG(t)
	const each = 20
	d := seedDeskDays(t, e, 2, 1)
	custs := make([]int64, 2*each)
	for i := range custs {
		custs[i] = addCustomer(t, e, true)
	}
	fwd, rev := []string{d.dates[0], d.dates[1]}, []string{d.dates[1], d.dates[0]}
	var mu sync.Mutex
	tally := map[string]int{}
	startTogether(2*each, func(i int) {
		dates := fwd
		if i >= each {
			dates = rev
		}
		res, err := holdDays(custs[i], dates, pgSettings())
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			t.Errorf("customer %d: %v", i, err)
			return
		}
		tally[res.Reason]++
	})
	if tally["ok"] != 1 {
		t.Errorf("%v, want exactly one ok", tally)
	}
	for reason := range tally {
		if reason != "ok" && reason != "full" && reason != "busy" {
			t.Errorf("unexpected answer %q (%v)", reason, tally)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM (SELECT purchase_id FROM cb_bookings GROUP BY purchase_id HAVING count(*) <> 2) x`); n != 0 {
		t.Errorf("%d purchases with a partial hold", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE status = 'held'`); n != 2 {
		t.Errorf("%d held bookings, want 2", n)
	}
}
