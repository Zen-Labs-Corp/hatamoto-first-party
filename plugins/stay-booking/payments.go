package main

import "strings"

// paymentView is an open Stripe Checkout session of a booking.
type paymentView struct {
	ID          int64  `json:"id"`
	SessionID   string `json:"session_id"`
	CheckoutURL string `json:"checkout_url"`
}

// openPayment is the booking's newest open session, nil when it has none.
func openPayment(bookingID int64) (*paymentView, error) {
	var p *paymentView
	err := dbJSON(`SELECT COALESCE((SELECT jsonb_build_object('id', id, 'session_id', session_id, 'checkout_url', checkout_url)
  FROM stay_payments WHERE booking_id = $1 AND status = 'open' ORDER BY id DESC LIMIT 1), 'null'::jsonb)`, &p, bookingID)
	return p, err
}

// openPayments is every open session of the booking.
func openPayments(bookingID int64) ([]paymentView, error) {
	var out []paymentView
	err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'session_id', session_id, 'checkout_url', checkout_url) ORDER BY id), '[]'::jsonb)
  FROM stay_payments WHERE booking_id = $1 AND status = 'open'`, &out, bookingID)
	return out, err
}

// Who a paid session is for, on a booking that is already confirmed.
const (
	payOwn      = "own"      // the session that confirmed the booking
	paySurplus  = "surplus"  // money for a booking that was paid or confirmed another way
	payRefunded = "refunded" // a surplus session already paid back
)

// payingSessionSQL ($1 booking, $2 session) tells whether the session is the
// one that paid a confirmed booking: the booking was confirmed with a payment
// (paid_cents > 0, so not at the hotel) and no other session of it is paid.
const payingSessionSQL = `SELECT to_jsonb(CASE
  WHEN (SELECT status FROM stay_payments WHERE booking_id = $1 AND session_id = $2) = 'refunded' THEN 'refunded'
  WHEN (SELECT paid_cents FROM stay_bookings WHERE id = $1) > 0
    AND NOT EXISTS (SELECT 1 FROM stay_payments WHERE booking_id = $1 AND session_id <> $2 AND status = 'paid') THEN 'own'
  ELSE 'surplus' END)`

func payingSession(bookingID int64, sessionID string) (string, error) {
	var who string
	err := dbJSON(payingSessionSQL, &who, bookingID, sessionID)
	return who, err
}

// recordPayment stores a Checkout session as open. Only Stripe ids and the
// Checkout page URL are kept.
func recordPayment(bookingID int64, sessionID, checkoutURL string, amount int64, currency string) error {
	return dbExec(`INSERT INTO stay_payments (booking_id, session_id, checkout_url, amount_cents, currency)
VALUES ($1, $2, $3, $4, $5)`, bookingID, sessionID, checkoutURL, amount, currency)
}

// markPaymentExpired closes an open session in the books. A paid one is left.
func markPaymentExpired(id int64) error {
	return dbExec(`UPDATE stay_payments SET status = 'expired', updated_at = now() WHERE id = $1 AND status = 'open'`, id)
}

// setPayPlan stores the split of a held booking: what is charged now and what
// is left for the hotel. It reports false when the booking is not held.
func setPayPlan(id int64, p payPlan) (bool, error) {
	n, err := dbExecN(`UPDATE stay_bookings SET pay_mode = $2, pay_now_cents = $3, balance_cents = $4, updated_at = now()
WHERE id = $1 AND status = 'held'`, id, p.Mode, p.PayNow, p.Balance)
	return n > 0, err
}

// markPaymentPaid closes the session in the books as paid and keeps Stripe's
// payment intent id for refunds. Stripe's event is the truth: a session the
// books had closed (expired, even when Stripe's expire call failed) is paid
// all the same. A paid or refunded session stays as it is.
func markPaymentPaid(bookingID int64, sessionID, paymentIntent string) error {
	var pi any
	if strings.HasPrefix(paymentIntent, "pi_") && idRe.MatchString(paymentIntent) {
		pi = paymentIntent
	}
	return dbExec(`UPDATE stay_payments SET status = 'paid', payment_intent = $3, updated_at = now()
WHERE booking_id = $1 AND session_id = $2 AND status IN ('open', 'expired')`, bookingID, sessionID, pi)
}

// markSessionExpired closes one session in the books. A paid one is left.
func markSessionExpired(bookingID int64, sessionID string) error {
	return dbExec(`UPDATE stay_payments SET status = 'expired', updated_at = now()
WHERE booking_id = $1 AND session_id = $2 AND status = 'open'`, bookingID, sessionID)
}

// markPaymentRefunded records a full refund of a session that took money for a
// booking that was never confirmed.
// It also keeps the payment intent, which a session never marked paid lacks.
func markPaymentRefunded(bookingID int64, sessionID, paymentIntent, refundID string, amount int64) error {
	var pi any
	if strings.HasPrefix(paymentIntent, "pi_") && idRe.MatchString(paymentIntent) {
		pi = paymentIntent
	}
	return dbExec(`UPDATE stay_payments SET status = 'refunded', payment_intent = COALESCE($5, payment_intent), refund_id = $3, refunded_cents = $4, updated_at = now()
WHERE booking_id = $1 AND session_id = $2 AND status IN ('open', 'expired', 'paid')`, bookingID, sessionID, refundID, amount, pi)
}

// reviveBooking points a booking whose hold ran out (held, or already expired)
// at a new hold and makes it held again, for a payment that arrived late. It
// reports false when the booking is in any other status.
func reviveBooking(id, holdID, unitID int64) (bool, error) {
	n, err := dbExecN(`UPDATE stay_bookings SET status = 'held', problem = '', hold_id = $2, unit_id = $3, updated_at = now()
WHERE id = $1 AND status IN ('held', 'expired')`, id, holdID, unitID)
	return n > 0, err
}

// flagAttention puts a held or expired booking in attention with a problem
// key: money arrived that the booking cannot take. It reports false when the
// booking is in any other status.
func flagAttention(id int64, problem string) (bool, error) {
	n, err := dbExecN(`UPDATE stay_bookings SET status = 'attention', problem = $2, updated_at = now()
WHERE id = $1 AND status IN ('held', 'expired')`, id, problem)
	return n > 0, err
}
