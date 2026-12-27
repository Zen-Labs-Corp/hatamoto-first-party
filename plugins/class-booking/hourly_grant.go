package main

// A room hold whose payment arrived after the tick released it ("late
// payment"): the booking is cancelled with its hold time kept and the purchase
// is paid. It is booked again when the slot is still free, else the whole
// purchase is refunded and the buyer told. Room bookings never go through
// rebookSeat or the credit-based day refund: there is no session and no credit.

// roomRebookSQL books the room again for a card booking the tick released
// before the payment arrived. $1 booking, $2 the room's hold_seq as Go read it.
// It is the rule of hourlyHoldSQL: nothing else live may overlap (with the room
// buffer after it) and hold_seq is bumped guarded by the value read, so a hold
// that committed in between makes this one answer "retry" on a fresh snapshot.
// Replays change nothing: only a cancelled card room booking with a hold time of
// a paid purchase is rebooked, once.
//
// A booking that spent plan units (allowance_used > 0) is never rebooked: its
// units go back when it is cancelled (allowanceReturnSQL), so it answers closed
// and the card part is refunded.
//
// Reasons: booked, retry, none (nothing to settle: a replay), closed (the
// customer is gone, the start has passed or plan units were spent), taken.
const roomRebookSQL = `WITH bk AS (SELECT b.id, b.room_id, b.customer_id, b.starts_at, b.ends_at, b.allowance_used
    FROM cb_bookings b JOIN cb_purchases p ON p.id = b.purchase_id
   WHERE b.id = $1::bigint AND b.room_id IS NOT NULL AND b.source = 'card' AND b.status = 'cancelled' AND b.hold_expires_at IS NOT NULL AND p.status = 'paid'),
 h AS (SELECT buffer_minutes FROM cb_room_hours WHERE room_id = (SELECT room_id FROM bk)),
 c AS (SELECT id FROM cb_customers WHERE id = (SELECT customer_id FROM bk) AND anonymised_at IS NULL),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM bk) THEN 'none'
    WHEN NOT EXISTS (SELECT 1 FROM c) OR (SELECT starts_at FROM bk) <= now() THEN 'closed'
    WHEN (SELECT allowance_used FROM bk) > 0 THEN 'closed'
    WHEN EXISTS (SELECT 1 FROM cb_bookings o, bk WHERE o.room_id = bk.room_id AND o.id <> bk.id
          AND (o.status IN ('booked', 'attended', 'no_show') OR (o.status = 'held' AND o.hold_expires_at > now()))
          AND bk.starts_at < o.ends_at + make_interval(mins => COALESCE((SELECT buffer_minutes FROM h), 0))
          AND bk.ends_at + make_interval(mins => COALESCE((SELECT buffer_minutes FROM h), 0)) > o.starts_at)
      OR EXISTS (SELECT 1 FROM cb_room_blocks k, bk WHERE k.room_id = bk.room_id AND bk.starts_at < k.ends_at AND bk.ends_at > k.starts_at)
      OR EXISTS (SELECT 1 FROM cb_sessions se, bk WHERE se.room_id = bk.room_id AND se.status = 'scheduled' AND bk.starts_at < se.ends_at AND bk.ends_at > se.starts_at)
      THEN 'taken'
    ELSE 'ok' END AS reason),
 lk AS (UPDATE cb_room_hours SET hold_seq = hold_seq + 1 WHERE room_id = (SELECT room_id FROM bk) AND hold_seq = $2::bigint AND (SELECT reason FROM why) = 'ok' RETURNING room_id),
 u AS (UPDATE cb_bookings y SET status = 'booked', hold_expires_at = NULL, cancelled_at = NULL, updated_at = now()
        FROM bk WHERE y.id = bk.id AND EXISTS (SELECT 1 FROM lk) RETURNING y.id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'booked', u.id FROM u ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM u) THEN 'booked' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END,
  'hold_seq', (SELECT hold_seq FROM cb_room_hours WHERE room_id = (SELECT room_id FROM bk)))`

// roomRefundSQL settles a room booking that cannot be rebooked: the whole
// purchase is due back to the card, the hold time is cleared so it is settled
// once, and the buyer is mailed. A purchase of nothing has no refund to make.
// $1 booking. true when it settled the booking.
const roomRefundSQL = `WITH bk AS (SELECT b.id, COALESCE(p.charged_cents, p.amount_cents) AS amount_cents FROM cb_bookings b JOIN cb_purchases p ON p.id = b.purchase_id
   WHERE b.id = $1::bigint AND b.room_id IS NOT NULL AND b.status = 'cancelled' AND b.source = 'card' AND b.hold_expires_at IS NOT NULL AND b.refund_state IS NULL AND p.status = 'paid'),
 u AS (UPDATE cb_bookings y SET hold_expires_at = NULL, refund_state = CASE WHEN bk.amount_cents > 0 THEN 'due' ELSE 'done' END, refund_cents = bk.amount_cents, updated_at = now()
        FROM bk WHERE y.id = bk.id RETURNING y.id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'booking_failed_refunded', id FROM u
        ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT to_jsonb(EXISTS (SELECT 1 FROM u))`

// roomRebookState is what roomRebookSQL answers.
type roomRebookState struct {
	Reason  string `json:"reason"`
	HoldSeq *int64 `json:"hold_seq"`
}

// rebookRoom settles a room booking whose payment arrived after its hold
// lapsed: booked again when the slot is free (repeating while it loses a race),
// else refunded in full. The answer is booked, refund, none (a replay) or,
// after bookTries tries, busy (the booking stays settled by the next grant
// replay). A Stripe failure leaves the refund due for the tick.
func rebookRoom(bookingID int64) (string, error) {
	var seq int64
	for range bookTries {
		var res roomRebookState
		if err := dbJSON(roomRebookSQL, &res, bookingID, seq); err != nil {
			return "", err
		}
		switch res.Reason {
		case "booked", "none":
			return res.Reason, nil
		case "retry":
			if res.HoldSeq != nil {
				seq = *res.HoldSeq
			}
			continue
		}
		return "refund", refundRoomBooking(bookingID)
	}
	return "busy", nil
}

// refundRoomBooking marks the booking's purchase due back and asks Stripe once.
func refundRoomBooking(bookingID int64) error {
	var settled bool
	if err := dbJSON(roomRefundSQL, &settled, bookingID); err != nil || !settled {
		return err
	}
	cfg, err := loadStripeConfig()
	if err != nil || !cfg.ready() {
		logStep("room refund config", err)
		return nil
	}
	if err := refundBooking(cfg, bookingID, newDeadline(rebookBudget)); err != nil {
		logStep("room refund", err) // stays due: the tick retries
	}
	return nil
}
