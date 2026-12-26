package main

import (
	"encoding/json"
	"time"
)

const (
	flowBatch      = 50
	flowBatches    = 5
	sessionBudget  = 4 * time.Second // Stripe time per batch of expired bookings
	retentionBatch = 50
)

// heldBatchSQL ($1 batch size) ends held bookings that have no live hold. The
// test is NOT EXISTS, never a join: the inventory's hourly cleanup deletes
// lapsed hold rows, and a booking whose hold row is gone must expire too. A
// booking another statement holds locked (a payment being confirmed) is
// skipped. It returns the bookings it ended, with their hold and their open
// Stripe sessions.
const heldBatchSQL = `WITH e AS (UPDATE stay_bookings SET status = 'expired', updated_at = now() WHERE id IN (
  SELECT b.id FROM stay_bookings b WHERE b.status = 'held'
    AND NOT EXISTS (SELECT 1 FROM stay_holds h WHERE h.id = b.hold_id AND h.expires_at > now())
  ORDER BY b.id LIMIT $1::int FOR UPDATE SKIP LOCKED) RETURNING id, hold_id)
SELECT COALESCE(jsonb_agg(jsonb_build_object('id', e.id, 'hold_id', e.hold_id,
  'sessions', (SELECT COALESCE(jsonb_agg(p.session_id), '[]'::jsonb) FROM stay_payments p WHERE p.booking_id = e.id AND p.status = 'open'))), '[]'::jsonb)
FROM e`

type expiredBooking struct {
	ID       int64    `json:"id"`
	HoldID   *int64   `json:"hold_id"`
	Sessions []string `json:"sessions"`
}

// expireHeldBookings flips held bookings without a live hold to expired, in
// batches while over() is false. Each ended booking gets its room released
// (a no-op when the hold row is already gone) and its open Stripe sessions
// closed, best effort (a session Stripe did not close stays open in the books): a session that cannot be closed ends by itself, and a
// payment that still arrives is handled as a late one. A confirmed booking is
// never touched: only held ones are selected.
func expireHeldBookings(over func() bool) error {
	for range flowBatches {
		if over() {
			return nil
		}
		var done []expiredBooking
		if err := dbJSON(heldBatchSQL, &done, flowBatch); err != nil {
			return err
		}
		closeEnded(done)
		if len(done) < flowBatch {
			return nil
		}
	}
	return nil
}

// closeEnded releases the rooms of ended bookings and closes their sessions.
func closeEnded(done []expiredBooking) {
	s, ready := readFlowSettings()
	dl := newDeadline(sessionBudget)
	for _, b := range done {
		if b.HoldID != nil {
			_ = releaseRoomHold(*b.HoldID)
		}
		for _, id := range b.Sessions {
			// Closed in the books only once Stripe confirmed it: a session
			// Stripe could not close may still be paid, and stays open here.
			if ready && s.stripeReady() && stripeExpireSessionBy(s, id, dl) == nil {
				_ = markSessionExpired(b.ID, id)
			}
		}
	}
}

// pruneBatchSQL ($1 days, $2 batch size) deletes the bookings whose check-out
// is more than $1 days past, never a held one, with every row that belongs to
// them (queued feed and clash emails excluded: their ref_id is a feed or event id), in one statement. It returns how many bookings it deleted.
const pruneBatchSQL = `WITH d AS (SELECT id FROM stay_bookings
  WHERE check_out < current_date - $1::int AND status <> 'held' ORDER BY id LIMIT $2::int FOR UPDATE SKIP LOCKED),
n AS (DELETE FROM stay_nights WHERE booking_id IN (SELECT id FROM d)),
x AS (DELETE FROM stay_booking_extras WHERE booking_id IN (SELECT id FROM d)),
p AS (DELETE FROM stay_payments WHERE booking_id IN (SELECT id FROM d)),
w AS (DELETE FROM stay_webhook_events WHERE booking_id IN (SELECT id FROM d)),
m AS (DELETE FROM stay_mail_queue WHERE ref_id IN (SELECT id FROM d) AND kind NOT IN ('owner_feed_broken', 'owner_feed_recovered', 'owner_channel_clash')),
b AS (DELETE FROM stay_bookings WHERE id IN (SELECT id FROM d) RETURNING 1)
SELECT to_jsonb((SELECT count(*) FROM b))`

// pruneOldBookings deletes bookings older than the retention (days after
// check-out) in bounded batches while over() is false. The next run goes on
// where this one stopped.
func pruneOldBookings(days int64, over func() bool) error {
	if days < 1 {
		return nil
	}
	for range flowBatches {
		if over() {
			return nil
		}
		var n json.Number
		if err := dbJSON(pruneBatchSQL, &n, days, retentionBatch); err != nil {
			return err
		}
		if c, err := n.Int64(); err != nil || c < retentionBatch {
			return err
		}
	}
	return nil
}
