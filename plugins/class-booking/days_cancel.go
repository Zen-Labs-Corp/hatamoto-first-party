package main

import (
	"time"
)

// Cancelling a desk day follows the day rule's own window (cb_rules.cancel_hours)
// instead of the global one, and a card-paid day pass cancelled in time goes
// back to the card, not into the ledger: the date's share of the purchase is
// refunded (days_refund.go). A pack's date returns to the lot as for any
// credit booking.

// windowFor is s for the session: for a day session its CancelWindowHours is the
// rule's cancel_hours, so cancelIsLate, cancelDeadline and cancelText read the
// right window. day tells whether the session is a desk day. A day session
// whose rule is gone keeps the global window.
func windowFor(sessionID int64, s settings) (settings, bool, error) {
	var row *struct {
		Kind  string `json:"kind"`
		Hours *int   `json:"hours"`
	}
	err := dbJSON(`SELECT (SELECT jsonb_build_object('kind', s.kind, 'hours', r.cancel_hours)
	   FROM cb_sessions s LEFT JOIN cb_rules r ON r.id = s.rule_id WHERE s.id = $1::bigint)`, &row, sessionID)
	if err != nil || row == nil || row.Kind != "day" {
		return s, false, err
	}
	if row.Hours != nil {
		s.CancelWindowHours = *row.Hours
	}
	return s, true, nil
}

// dayCancelSQL is cancelSQL for a desk day, with the same arguments and the
// same lateness check ($3). It differs in one thing: a booking paid by card
// (source 'card', its purchase a paid Stripe purchase of a drop-in day pass)
// that ends "cancelled" gets no ledger row back; it is marked refund_state
// 'due' with refund_cents = charged_cents / credits (amount_cents when the charge is unknown), the share of its own date,
// and the caller refunds it. Its '-1 booking' row stays, so the credit of that
// date is spent and cannot be used again. A late cancel with the forfeit rule
// refunds nothing. Packs and credit bookings return their credit as before.
// cancelled lists the bookings cancelled in time: the caller gives their plan
// units back (allowanceReturnSQL), a late cancel gets none.
const dayCancelSQL = `WITH b AS (SELECT bk.id, bk.starts_at, (bk.starts_at - make_interval(hours => $4::int) <= now()) AS late,
     (bk.source = 'card' AND pu.method = 'stripe' AND pu.status = 'paid' AND pr.kind = 'drop-in' AND pr.applies_to = 'kind:day'
       AND COALESCE(pu.credits, 0) > 0 AND COALESCE(pu.charged_cents, pu.amount_cents) / pu.credits > 0) AS card_day,
     (COALESCE(pu.charged_cents, pu.amount_cents) / NULLIF(pu.credits, 0))::int AS share
   FROM cb_bookings bk LEFT JOIN cb_purchases pu ON pu.id = bk.purchase_id LEFT JOIN cb_products pr ON pr.id = pu.product_id
   WHERE bk.session_id = $1::bigint AND bk.customer_id = $2::bigint AND bk.status = 'booked' AND bk.starts_at > now()),
 u AS (UPDATE cb_bookings x SET status = CASE WHEN b.late AND $5::text = 'forfeit' THEN 'late_cancelled' ELSE 'cancelled' END,
     cancelled_at = now(), updated_at = now(),
     refund_state = CASE WHEN b.card_day AND NOT (b.late AND $5::text = 'forfeit') THEN 'due' END,
     refund_cents = CASE WHEN b.card_day AND NOT (b.late AND $5::text = 'forfeit') THEN b.share END
   FROM b WHERE x.id = b.id AND x.status = 'booked' AND b.late = $3::boolean RETURNING x.id, x.status, x.source, x.purchase_id, x.refund_state),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
   SELECT $2::bigint, -(SELECT sum(d.delta) FROM cb_credits d WHERE d.booking_id = u.id AND d.kind = 'session' AND d.reason = 'booking'), 'cancel', u.purchase_id, u.id, (SELECT c.expires_at FROM cb_credits c WHERE c.booking_id = u.id AND c.kind = 'session' AND c.reason = 'booking' LIMIT 1)
   FROM u WHERE EXISTS (SELECT 1 FROM cb_credits d WHERE d.booking_id = u.id AND d.kind = 'session' AND d.reason = 'booking') AND u.status = 'cancelled' AND u.refund_state IS NULL
     AND NOT EXISTS (SELECT 1 FROM cb_purchases pu WHERE pu.id = u.purchase_id AND pu.status = 'refunded') RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT CASE WHEN u.status = 'late_cancelled' THEN 'late_cancel' ELSE 'cancelled' END, u.id FROM u
   ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $6::text, $7::text, 'booking_cancel', 'booking', u.id, CASE WHEN $8::boolean THEN 'waived' ELSE '' END FROM u WHERE $6::text <> '' RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM b), 'done', EXISTS (SELECT 1 FROM u), 'late_now', COALESCE((SELECT late FROM b), false),
  'credit_back', EXISTS (SELECT 1 FROM k), 'refund_booking', (SELECT id FROM u WHERE refund_state = 'due'),
  'cancelled', COALESCE((SELECT jsonb_agg(id) FROM u WHERE status = 'cancelled'), '[]'::jsonb))`

// refundShareSQL is what a card-paid day booking $1 gets back if it is
// cancelled in time: the share of its date and the currency. Null for a
// booking that is not a card-paid day pass.
const refundShareSQL = `SELECT (SELECT jsonb_build_object('cents', (COALESCE(pu.charged_cents, pu.amount_cents) / pu.credits)::int, 'currency', pu.currency)
   FROM cb_bookings bk JOIN cb_purchases pu ON pu.id = bk.purchase_id JOIN cb_products pr ON pr.id = pu.product_id
  WHERE bk.id = $1::bigint AND bk.source = 'card' AND pu.method = 'stripe' AND pu.status = 'paid' AND pr.kind = 'drop-in'
    AND pr.applies_to = 'kind:day' AND COALESCE(pu.credits, 0) > 0 AND COALESCE(pu.charged_cents, pu.amount_cents) / pu.credits > 0)`

// cardRefundLine is the cancel screen's line for a card-paid day: what comes
// back to the card, "" when nothing does.
func cardRefundLine(bookingID int64) (string, error) {
	var share *struct {
		Cents    int    `json:"cents"`
		Currency string `json:"currency"`
	}
	if err := dbJSON(refundShareSQL, &share, bookingID); err != nil || share == nil {
		return "", err
	}
	return "You get " + money(share.Cents, share.Currency) + " back on your card.", nil
}

// refundAfterCancel refunds a card-paid day cancelled in time. The customer's
// cancel is done either way: a Stripe or settings error is logged and leaves
// refund_state 'due' for the tick (days_tick.go) to retry.
func refundAfterCancel(bookingID int64) {
	cfg, err := loadStripeConfig()
	if err != nil {
		logStep("cancel refund config", err)
		return
	}
	if !cfg.ready() {
		return
	}
	if err := refundBooking(cfg, bookingID, newDeadline(5*time.Second)); err != nil {
		logStep("cancel refund", err)
	}
}
