package main

import (
	"errors"
	"strconv"
	"strings"
)

// Outcomes of completeBalance, stored in stay_webhook_events.outcome.
const (
	outBalancePaid = "balance_paid" // the balance was paid and recorded
	outBalanceLate = "late"         // the booking was cancelled or its balance paid already
	outBalanceBusy = "busy"         // a cancellation is running: not decided, the event is retried
)

// balancePaidSQL ($1 booking, $2 session, $3 payment intent or NULL, $4 amount
// in cents, $5 currency in upper case) is the whole balance payment. The
// session row (kind balance, open or expired, same amount and currency)
// becomes paid; the booking, when it is confirmed or arrived and its balance
// is unpaid, gets balance_paid_at, paid_cents plus the amount and
// balance_cents 0; the balance_paid mail is queued, its payload the amount paid. It is one statement, so a
// replay changes nothing. The result says what happened: balance_paid,
// duplicate (the session was paid before), busy (a cancellation of the booking
// is running and decides first), late (the booking cannot take the balance) or mismatch (amount or currency differ from the session's).
const balancePaidSQL = `WITH b AS (SELECT id, status, balance_paid_at, cancel_claimed_at > now() - interval '` + cancelLease + `' AS cancelling FROM stay_bookings WHERE id = $1 FOR UPDATE),
p AS (UPDATE stay_payments SET status = 'paid', payment_intent = $3::text, updated_at = now()
  WHERE booking_id = $1 AND session_id = $2 AND kind = 'balance' AND status IN ('open', 'expired')
    AND amount_cents = $4::bigint AND currency = $5::text
    AND (SELECT status FROM b) IN ('confirmed', 'arrived') AND (SELECT balance_paid_at FROM b) IS NULL
    AND NOT COALESCE((SELECT cancelling FROM b), false) RETURNING amount_cents),
u AS (UPDATE stay_bookings SET balance_paid_at = now(), paid_cents = paid_cents + (SELECT amount_cents FROM p), balance_cents = 0, updated_at = now()
  WHERE id = $1 AND EXISTS (SELECT 1 FROM p) RETURNING id),
q AS (INSERT INTO stay_mail_queue (kind, ref_id, payload) SELECT 'balance_paid', id, (SELECT amount_cents FROM p)::text FROM u RETURNING 1)
SELECT jsonb_build_object('outcome', CASE WHEN EXISTS (SELECT 1 FROM u) THEN 'balance_paid'
  WHEN (SELECT status FROM stay_payments WHERE booking_id = $1 AND session_id = $2) IN ('paid', 'refunded') THEN 'duplicate'
  WHEN COALESCE((SELECT cancelling FROM b), false) AND (SELECT status FROM b) IN ('confirmed', 'arrived') THEN 'busy'
  WHEN (SELECT status FROM b) NOT IN ('confirmed', 'arrived') OR (SELECT balance_paid_at FROM b) IS NOT NULL THEN 'late'
  ELSE 'mismatch' END)`

// completeBalance records a paid balance session on its booking, once. amount
// and cur are what Stripe took (cur in Stripe's lower case). A repeated session
// is a duplicate and changes nothing. An amount or currency that differs from
// the session's is never booked: the owner is told. Money that arrives for a
// cancelled booking, or for a balance paid by another session, is paid back in
// full under a key of its own session, after the owner was told.
func completeBalance(b *bookingView, sessionID, paymentIntent string, amount int64, cur string) (string, error) {
	var pi any
	if strings.HasPrefix(paymentIntent, "pi_") && idRe.MatchString(paymentIntent) {
		pi = paymentIntent
	}
	var res struct {
		Outcome string `json:"outcome"`
	}
	if err := dbJSON(balancePaidSQL, &res, b.ID, sessionID, pi, amount, strings.ToUpper(cur)); err != nil {
		return "", err
	}
	switch res.Outcome {
	case outBalancePaid:
		return outBalancePaid, nil
	case outDuplicate:
		return outDuplicate, nil
	case outMismatch:
		_ = enqueueMail(mailOwnerAlert, b.ID, "")
		return outMismatch, nil
	case outBalanceBusy:
		return "", errors.New("balance paid during a cancellation")
	}
	// late is decided on the booking row's newest state and the session row's
	// older snapshot: a delivery that waited for another one of the same session
	// is its duplicate, not a second payment.
	var paid bool
	if err := dbJSON(`SELECT EXISTS (SELECT 1 FROM stay_payments WHERE booking_id = $1 AND session_id = $2 AND status IN ('paid', 'refunded'))`,
		&paid, b.ID, sessionID); err != nil {
		return "", err
	}
	if paid {
		return outDuplicate, nil
	}
	if err := markSessionExpired(b.ID, sessionID); err != nil {
		return "", err
	}
	_ = enqueueMail(mailOwnerAlert, b.ID, "")
	if _, err := refundLateMail(b, sessionID, paymentIntent, amount, true, mailLateRefund, balanceRefundPrefix+strconv.FormatInt(amount, 10)); err != nil {
		return "", err
	}
	return outBalanceLate, nil
}

// balanceRefundPrefix starts the payload of the late_refund mail of a balance
// payment that was paid back; the cents follow.
const balanceRefundPrefix = "balance:"
