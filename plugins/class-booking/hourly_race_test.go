package main

import (
	"sync"
	"testing"
	"time"
)

// roomRaceRounds is how many days TestRoomRaceOverlapping races for: a lost
// race needs two statements to overlap, which one round rarely does.
const roomRaceRounds = 6

// roomOverlapSQL counts pairs of live bookings of the rig's room that collide
// (the buffer applies after a booking), which must be 0.
const roomOverlapSQL = `SELECT count(*) FROM cb_bookings a JOIN cb_bookings b ON b.room_id = a.room_id AND a.id < b.id
  JOIN cb_room_hours h ON h.room_id = a.room_id
 WHERE a.room_id = $1 AND a.status IN ('held', 'booked') AND b.status IN ('held', 'booked')
   AND b.starts_at < a.ends_at + make_interval(mins => h.buffer_minutes) AND b.ends_at + make_interval(mins => h.buffer_minutes) > a.starts_at`

// TestRoomRaceOverlapping (ISC-1): 50 customers hold starts that all collide
// with each other (buffer included, the last one by its buffer only) on one
// room at once. Exactly one gets it, the others are told it is taken.
func TestRoomRaceOverlapping(t *testing.T) {
	r := newRoomRig(t) // installs callHost before any goroutine starts
	const n = 50
	custs := make([]int64, n*roomRaceRounds) // a customer holds one room at a time
	for i := range custs {
		custs[i] = addCustomer(t, r.e, true)
	}
	// With a 15 minute buffer a booking of 60 minutes collides with every other
	// start from 10:00 to 11:00, and 11:00 for 30 minutes collides with 10:00
	// only through the buffer.
	type ask struct{ h, m, mins int }
	asks := []ask{{10, 0, 60}, {10, 15, 60}, {10, 30, 60}, {10, 45, 60}, {11, 0, 60}, {11, 0, 30}}
	for round := range roomRaceRounds {
		day := r.day.AddDate(0, 0, round)
		var mu sync.Mutex
		tally := map[string]int{}
		startTogether(n, func(i int) {
			a := asks[i%len(asks)]
			start := day.Add(time.Duration(a.h*60+a.m) * time.Minute)
			res, err := holdRoom(custs[round*n+i], r.room, start, time.Duration(a.mins)*time.Minute, holdOnline, r.s)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("customer %d: %v", i, err)
				return
			}
			tally[res.Reason]++
		})
		if tally["ok"] != 1 || tally["taken"] != n-1 {
			t.Errorf("round %d: %v, want 1 ok and %d taken", round, tally, n-1)
		}
	}
	if got := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE room_id = $1 AND status = 'held'`, r.room); got != roomRaceRounds {
		t.Errorf("%d held bookings, want %d (one a day)", got, roomRaceRounds)
	}
	if got := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE status = 'pending'`); got != roomRaceRounds {
		t.Errorf("%d pending purchases, want %d", got, roomRaceRounds)
	}
	if got := count(t, r.e, roomOverlapSQL, r.room); got != 0 {
		t.Errorf("%d overlapping pairs of live bookings", got)
	}
}

// Slots that touch without a buffer are both held when asked at once.
func TestRoomRaceBackToBack(t *testing.T) {
	r := newRoomRig(t)
	seed(t, r.e, `UPDATE cb_room_hours SET buffer_minutes = 0 WHERE room_id = $1`, r.room)
	a, b := addCustomer(t, r.e, true), addCustomer(t, r.e, true)
	results := make([]roomHold, 2)
	startTogether(2, func(i int) {
		res, err := holdRoom([]int64{a, b}[i], r.room, r.at(10+i, 0), time.Hour, holdOnline, r.s)
		if err != nil {
			t.Errorf("hold %d: %v", i, err)
		}
		results[i] = res
	})
	if results[0].Reason != "ok" || results[1].Reason != "ok" {
		t.Errorf("10:00 and 11:00: %+v, want both ok", results)
	}
	if got := count(t, r.e, roomOverlapSQL, r.room); got != 0 {
		t.Errorf("%d overlapping pairs", got)
	}
}

// ISC-2: a hold that ran out no longer blocks the slot, and the tick lets go of it.
func TestRoomHoldLapsedFreesSlot(t *testing.T) {
	r := newRoomRig(t)
	old, c := addCustomer(t, r.e, true), addCustomer(t, r.e, true)
	seed(t, r.e, `INSERT INTO cb_bookings (room_id, customer_id, starts_at, ends_at, status, source, hold_expires_at)
	  VALUES ($1, $2, $3::timestamptz, $4::timestamptz, 'held', 'card', now() - interval '1 minute')`,
		r.room, old, r.at(10, 0).Format(time.RFC3339), r.at(11, 0).Format(time.RFC3339))
	if res := r.hold(t, c, r.at(10, 0), 60); res.Reason != "ok" {
		t.Fatalf("slot of a lapsed hold: %+v", res)
	}
	if err := dbExec(releaseHoldsSQL); err != nil {
		t.Fatal(err)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'cancelled' AND cancelled_at IS NOT NULL`, old); n != 1 {
		t.Errorf("the lapsed hold was not cancelled by the tick")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'held'`, c); n != 1 {
		t.Errorf("the new hold was cancelled by the tick")
	}
}
