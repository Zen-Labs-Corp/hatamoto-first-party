package main

import (
	"time"
)

// rebookBudget bounds the Stripe calls a lapsed day purchase makes in the
// webhook (10 s hook limit).
const rebookBudget = 8 * time.Second

// lapsedDayBookingsSQL are the days of paid purchase $1 the tick released
// before the payment arrived and nobody settled yet, in id order.
const lapsedDayBookingsSQL = `SELECT COALESCE(jsonb_agg(b.id ORDER BY b.id), '[]'::jsonb) FROM cb_bookings b JOIN cb_purchases p ON p.id = b.purchase_id
 WHERE b.purchase_id = $1::bigint AND b.status = 'cancelled' AND b.source = 'card' AND b.hold_expires_at IS NOT NULL AND p.status = 'paid'`

// lateRefundSQL settles a day that cannot be rebooked: the share of the
// purchase is due back to the card, one credit of the lot is voided (a "-1
// refund" row), the hold time is cleared so it is settled once, and the buyer
// is mailed. $1 booking. true when it settled the booking.
const lateRefundSQL = `WITH bk AS (SELECT b.id, b.customer_id, b.purchase_id, COALESCE(p.charged_cents, p.amount_cents) / NULLIF(p.credits, 0) AS share
    FROM cb_bookings b JOIN cb_purchases p ON p.id = b.purchase_id
   WHERE b.id = $1::bigint AND b.status = 'cancelled' AND b.source = 'card' AND b.hold_expires_at IS NOT NULL AND b.refund_state IS NULL AND p.status = 'paid'),
 u AS (UPDATE cb_bookings y SET hold_expires_at = NULL, refund_state = CASE WHEN COALESCE(bk.share, 0) > 0 THEN 'due' ELSE 'done' END, refund_cents = COALESCE(bk.share, 0), updated_at = now()
        FROM bk WHERE y.id = bk.id RETURNING y.id, y.customer_id, y.purchase_id),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) SELECT customer_id, -1, 'refund', purchase_id FROM u RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'booking_failed_refunded', id FROM u
        ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT to_jsonb(EXISTS (SELECT 1 FROM u))`

// queueBookedSQL queues the one booked mail of day purchase $1, for its first
// booked day, when it has one.
const queueBookedSQL = `INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'booked', min(b.id) FROM cb_bookings b WHERE b.purchase_id = $1::bigint AND b.status = 'booked'
 HAVING count(*) > 0 ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING`

// rebookDayPurchase settles every day of a paid purchase that lapsed before
// the payment arrived: it books the day again when it is still free, else
// refunds its share and tells the buyer. It reports whether any day was booked
// again. mailed says the grant already queued the booked mail; otherwise one
// is queued for the first booked day. A replay finds nothing left to settle.
// A Stripe failure leaves the refund due for the tick; the grant still counts.
func rebookDayPurchase(purchase int64, mailed bool) (bool, error) {
	var ids []int64
	if err := dbJSON(lapsedDayBookingsSQL, &ids, purchase); err != nil {
		return false, err
	}
	booked := false
	var refunded []int64
	for _, id := range ids {
		res, err := rebookSeat(id)
		if err != nil {
			return booked, err
		}
		if res == "booked" {
			booked = true
			continue
		}
		var settled bool
		if err := dbJSON(lateRefundSQL, &settled, id); err != nil {
			return booked, err
		}
		if settled {
			refunded = append(refunded, id)
		}
	}
	if booked && !mailed {
		if err := dbExec(queueBookedSQL, purchase); err != nil {
			return booked, err
		}
	}
	if len(refunded) == 0 {
		return booked, nil
	}
	cfg, err := loadStripeConfig()
	if err != nil || !cfg.ready() {
		logStep("day refund config", err)
		return booked, nil
	}
	dl := newDeadline(rebookBudget)
	for _, id := range refunded {
		if err := refundBooking(cfg, id, dl); err != nil {
			logStep("day refund", err) // stays due: the tick retries
		}
	}
	return booked, nil
}

// guestOfPurchaseSQL is the email of the customer of purchase $1 when they
// have never signed in (a guest who held the days without an account).
const guestOfPurchaseSQL = `SELECT to_jsonb((SELECT c.email FROM cb_purchases p JOIN cb_customers c ON c.id = p.customer_id
  WHERE p.id = $1::bigint AND c.signed_in_at IS NULL AND c.anonymised_at IS NULL))`

// guestSigninLink mails a guest the link to the account after their first paid
// purchase, in own sign-in mode, within the sign-in caps. Failures are logged
// only: the payment is granted either way.
func guestSigninLink(purchase int64) {
	var email *string
	if err := dbJSON(guestOfPurchaseSQL, &email, purchase); err != nil || email == nil {
		if err != nil {
			logStep("guest link lookup", err)
		}
		return
	}
	s, err := loadSettings()
	if err != nil {
		logStep("guest link settings", err)
		return
	}
	if s.siteSignin() || !signinAllowed(*email, s.SigninLinksPerHour) {
		return
	}
	sendSigninLink(*email, "/account", s)
}
