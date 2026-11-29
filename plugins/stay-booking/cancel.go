package main

import "time"

// Outcomes of cancelBooking.
const (
	cancelDone    = "cancelled" // the booking is cancelled, the refund (if any) is sent
	cancelRefused = "refused"   // not confirmed, or the cancellation rule does not allow it
	cancelBusy    = "busy"      // another cancellation of the booking is running
	cancelRetry   = "tryagain"  // Stripe or the database failed; the booking is unchanged
)

// cancelBudget is the time the refund may spend on Stripe; the route may run
// 10 s.
const cancelBudget = 6 * time.Second

// cancelLease is how long a claim keeps other cancellations of the booking out.
// A request that died after claiming does not block the booking for good, and
// the refund's idempotency key makes the retry reuse the refund already made.
const cancelLease = "2 minutes"

type cancelResult struct {
	Outcome  string
	Refunded int64 // cents refunded by this call
}

// claimCancelSQL ($1 booking) takes the booking's cancellation: one confirmed
// booking, one claimant at a time.
const claimCancelSQL = `UPDATE stay_bookings SET cancel_claimed_at = now()
WHERE id = $1 AND status = 'confirmed'
  AND (cancel_claimed_at IS NULL OR cancel_claimed_at < now() - interval '` + cancelLease + `')`

func claimCancel(id int64) (bool, error) {
	n, err := dbExecN(claimCancelSQL, id)
	return n > 0, err
}

func releaseCancel(id int64) {
	_ = dbExec(`UPDATE stay_bookings SET cancel_claimed_at = NULL WHERE id = $1 AND status = 'confirmed'`, id)
}

// cancelledSQL ($1 booking, $2 refunded cents, $3 refund id or "", $4 session
// id) is the whole bookkeeping of a cancellation in one statement: the booking
// is cancelled with what was refunded, the payment is marked refunded and the
// booking's own nights are released. Other bookings' nights are not touched.
const cancelledSQL = `WITH u AS (UPDATE stay_bookings SET status = 'cancelled', refunded_cents = refunded_cents + $2::bigint,
    cancelled_at = now(), cancel_claimed_at = NULL, updated_at = now()
  WHERE id = $1 AND status = 'confirmed' RETURNING id),
p AS (UPDATE stay_payments SET status = 'refunded', refund_id = NULLIF($3::text, ''), refunded_cents = $2::bigint, updated_at = now()
  WHERE booking_id = (SELECT id FROM u) AND session_id = $4::text AND status = 'paid' AND $3::text <> '' RETURNING 1),
n AS (DELETE FROM stay_nights WHERE booking_id = (SELECT id FROM u) RETURNING 1)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u))`

// paidSession is the booking's paid Checkout session: the one a refund goes to.
type paidSession struct {
	SessionID     string `json:"session_id"`
	PaymentIntent string `json:"payment_intent"`
}

func paidPayment(bookingID int64) (*paidSession, error) {
	var p *paidSession
	err := dbJSON(`SELECT COALESCE((SELECT jsonb_build_object('session_id', session_id, 'payment_intent', payment_intent)
  FROM stay_payments WHERE booking_id = $1 AND status = 'paid' ORDER BY id DESC LIMIT 1), 'null'::jsonb)`, &p, bookingID)
	return p, err
}

// cancelBooking cancels a confirmed booking under the cancellation rule
// (refundFor): before the deadline it refunds what was paid, a non-refundable
// or pay-at-hotel booking cancels with no Stripe call, and after the deadline
// it does nothing (cancelRefused). The cancellation is claimed first and the
// refund carries an idempotency key, so a double click makes one refund. The
// nights are released only after the refund went through. by says who asks; the
// rule is the same for everyone.
func cancelBooking(id int64, by string) (cancelResult, error) {
	_ = by
	claimed, err := claimCancel(id)
	if err != nil {
		return cancelResult{Outcome: cancelRetry}, err
	}
	if !claimed {
		if b, err := bookingByID(id); err == nil && b != nil && b.Status == "confirmed" {
			return cancelResult{Outcome: cancelBusy}, nil
		}
		return cancelResult{Outcome: cancelRefused}, nil
	}
	fail := func(err error) (cancelResult, error) {
		releaseCancel(id)
		return cancelResult{Outcome: cancelRetry}, err
	}
	s, ok := readFlowSettings()
	if !ok {
		return fail(errProviderDown)
	}
	b, err := bookingByID(id)
	if err != nil || b == nil {
		return fail(err)
	}
	amount, canCancel, _ := refundFor(b.refund(), hotelToday(s.Loc))
	if !canCancel {
		releaseCancel(id)
		return cancelResult{Outcome: cancelRefused}, nil
	}
	var session, refundID string
	if amount > 0 {
		p, err := paidPayment(id)
		if err != nil {
			return fail(err)
		}
		if p == nil || p.PaymentIntent == "" {
			releaseCancel(id) // paid money with no payment to refund it to: the owner must look
			_ = enqueueMail(mailOwnerAlert, id, "")
			return cancelResult{Outcome: cancelRetry}, errProviderRefused
		}
		session = p.SessionID
		if refundID, err = stripeRefund(s, p.PaymentIntent, amount, idemKey(b.PayCode, "refund"), newDeadline(cancelBudget)); err != nil {
			return fail(err)
		}
	}
	var out struct {
		Done bool `json:"done"`
	}
	if err := dbJSON(cancelledSQL, &out, id, amount, refundID, session); err != nil {
		return fail(err) // the refund is made; the retry reuses it by its key
	}
	if !out.Done {
		return cancelResult{Outcome: cancelRefused}, nil
	}
	if err := enqueueMail(mailCancel, id, ""); err != nil {
		logLine("stay-booking cancel mail not queued")
	}
	_ = enqueueMail(mailOwnerCancel, id, "")
	return cancelResult{Outcome: cancelDone, Refunded: amount}, nil
}
