package main

import (
	"encoding/json"
	"time"
)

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

// cancelledSQL ($1 booking, $2 refunded cents in all, $3 jsonb array of
// {"session", "refund", "cents"}, one per refunded session) is the whole
// bookkeeping of a cancellation in one statement: the booking is cancelled with
// what was refunded, each refunded payment is marked refunded with its own
// refund id and amount, the booking's open balance sessions are closed and the
// booking's own nights are released. Other bookings' nights are not touched.
const cancelledSQL = `WITH u AS (UPDATE stay_bookings SET status = 'cancelled', refunded_cents = refunded_cents + $2::bigint,
    cancelled_at = now(), cancel_claimed_at = NULL, updated_at = now()
  WHERE id = $1 AND status = 'confirmed' RETURNING id),
p AS (UPDATE stay_payments sp SET status = 'refunded', refund_id = x.refund, refunded_cents = x.cents, updated_at = now()
  FROM jsonb_to_recordset($3::jsonb) AS x(session text, refund text, cents bigint)
  WHERE sp.booking_id = (SELECT id FROM u) AND sp.session_id = x.session AND sp.status = 'paid' AND x.refund <> '' RETURNING 1),
o AS (UPDATE stay_payments SET status = 'expired', updated_at = now()
  WHERE booking_id = (SELECT id FROM u) AND kind = 'balance' AND status = 'open' RETURNING 1),
n AS (DELETE FROM stay_nights WHERE booking_id = (SELECT id FROM u) RETURNING 1)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u))`

// paidSession is one paid Checkout session of the booking: a refund goes to
// its payment intent.
type paidSession struct {
	SessionID     string `json:"session_id"`
	PaymentIntent string `json:"payment_intent"`
	Kind          string `json:"kind"`
	Amount        int64  `json:"amount_cents"`
}

// paidPayments lists the booking's paid sessions, the balance first, then the
// deposit.
func paidPayments(bookingID int64) ([]paidSession, error) {
	var out []paidSession
	err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('session_id', session_id, 'payment_intent', COALESCE(payment_intent, ''),
  'kind', kind, 'amount_cents', amount_cents) ORDER BY (kind = 'balance') DESC, id DESC), '[]'::jsonb)
  FROM stay_payments WHERE booking_id = $1 AND status = 'paid'`, &out, bookingID)
	return out, err
}

// refundPart is one Stripe refund of a cancellation: cents of one session.
type refundPart struct {
	Session string `json:"session"`
	Intent  string `json:"-"`
	Kind    string `json:"-"`
	Cents   int64  `json:"cents"`
	Refund  string `json:"refund"` // Stripe's refund id, set once it was made
}

// refundPlan splits amount over the paid sessions in the order given, each at
// most its own amount; a session that gets nothing is left out.
func refundPlan(amount int64, paid []paidSession) []refundPart {
	var parts []refundPart
	for _, p := range paid {
		if amount <= 0 {
			break
		}
		cents := min(amount, p.Amount)
		if cents <= 0 {
			continue
		}
		parts = append(parts, refundPart{Session: p.SessionID, Intent: p.PaymentIntent, Kind: p.Kind, Cents: cents})
		amount -= cents
	}
	return parts
}

// refundable is true when the parts add up to amount and each has a payment
// intent to be refunded to.
func refundable(parts []refundPart, amount int64) bool {
	var sum int64
	for _, p := range parts {
		if p.Intent == "" {
			return false
		}
		sum += p.Cents
	}
	return sum == amount
}

// refundKey is the idempotency key of a part's refund: the deposit keeps the
// key of 0.2 (a retried cancel of that version reuses its refund), the balance
// has its own.
func refundKey(payCode, kind string) string {
	if kind == payKindBalance {
		return idemKey(payCode, "refund-balance")
	}
	return idemKey(payCode, "refund")
}

// openBalanceSessions lists the booking's open balance sessions, to be closed
// at Stripe once the booking is cancelled.
func openBalanceSessions(bookingID int64) ([]paymentView, error) {
	var out []paymentView
	err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'session_id', session_id) ORDER BY id), '[]'::jsonb)
  FROM stay_payments WHERE booking_id = $1 AND status = 'open' AND kind = 'balance'`, &out, bookingID)
	return out, err
}

// expireBalanceSessions closes the listed sessions at Stripe, best effort: the
// books closed them with the cancellation, and a payment that still arrives is
// refunded as late.
func expireBalanceSessions(s flowSettings, open []paymentView) {
	for _, p := range open {
		_ = stripeExpireSession(s, p.SessionID)
	}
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
	parts := []refundPart{} // "[]" and not null for the statement
	if amount > 0 {
		paid, err := paidPayments(id)
		if err != nil {
			return fail(err)
		}
		parts = refundPlan(amount, paid)
		if !refundable(parts, amount) {
			releaseCancel(id) // paid money with no payment to refund it to: the owner must look
			_ = enqueueMail(mailOwnerAlert, id, "")
			return cancelResult{Outcome: cancelRetry}, errProviderRefused
		}
		dl := newDeadline(cancelBudget)
		for i := range parts {
			if parts[i].Refund, err = stripeRefund(s, parts[i].Intent, parts[i].Cents, refundKey(b.PayCode, parts[i].Kind), dl); err != nil {
				return fail(err) // a part already refunded is reused by its key on the retry
			}
		}
	}
	open, err := openBalanceSessions(id)
	if err != nil {
		return fail(err)
	}
	partsJSON, err := json.Marshal(parts)
	if err != nil {
		return fail(err)
	}
	var out struct {
		Done bool `json:"done"`
	}
	if err := dbJSON(cancelledSQL, &out, id, amount, string(partsJSON)); err != nil {
		return fail(err) // the refunds are made; the retry reuses them by their keys
	}
	if !out.Done {
		return cancelResult{Outcome: cancelRefused}, nil
	}
	expireBalanceSessions(s, open)
	if err := enqueueMail(mailCancel, id, ""); err != nil {
		logLine("stay-booking cancel mail not queued")
	}
	_ = enqueueMail(mailOwnerCancel, id, "")
	return cancelResult{Outcome: cancelDone, Refunded: amount}, nil
}
