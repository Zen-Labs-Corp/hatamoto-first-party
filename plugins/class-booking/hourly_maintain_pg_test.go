package main

import (
	"testing"
	"time"
)

func TestMaintainPurgesOldRoomBlocks(t *testing.T) {
	r := newRoomRig(t)
	block := func(endedAgo time.Duration) {
		end := time.Now().Add(-endedAgo)
		seed(t, r.e, `INSERT INTO cb_room_blocks (room_id, starts_at, ends_at) VALUES ($1, $2, $3)`, r.room, end.Add(-time.Hour), end)
	}
	block(31 * 24 * time.Hour)
	block(29 * 24 * time.Hour)
	block(-48 * time.Hour) // still to come
	// A booking is never deleted by this step.
	seed(t, r.e, `INSERT INTO cb_bookings (room_id, customer_id, starts_at, ends_at, status, source)
		VALUES ($1, $2, now() - interval '60 days', now() - interval '60 days' + interval '1 hour', 'attended', 'desk')`, r.room, addCustomer(t, r.e, true))
	for range 2 { // the second run changes nothing
		maintain(time.Minute)
		if n := count(t, r.e, `SELECT count(*) FROM cb_room_blocks`); n != 2 {
			t.Fatalf("%d blocks left, want the two newer ones", n)
		}
		if n := count(t, r.e, `SELECT count(*) FROM cb_room_blocks WHERE ends_at < now() - interval '30 days'`); n != 0 {
			t.Error("an old block is still there")
		}
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE room_id = $1`, r.room); n != 1 {
		t.Errorf("%d room bookings, want 1", n)
	}
}
