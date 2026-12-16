package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
)

// refundMaxAttempts is how many times Stripe may refuse a refund before the
// row becomes refund_failed and the Status tab warns the owner. A refused row
// waits 1, 2, 4 ... hours between attempts and never blocks the rows behind it.
const refundMaxAttempts = 5

// refundRowsSQL lists the rows to give back: money that was taken (it has a
// payment intent) and not yet returned. $1 is one booking, or 0 for any.
const refundRowsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'intent', stripe_intent_id, 'amount', amount_cents - refunded_cents)
   ORDER BY id), '[]'::jsonb)
 FROM (SELECT id, stripe_intent_id, amount_cents, refunded_cents FROM tb_payments
   WHERE status = 'refund_due' AND stripe_intent_id IS NOT NULL AND (refund_next_at IS NULL OR refund_next_at <= now()) AND ($1::bigint = 0 OR booking_id = $1::bigint)
   ORDER BY id LIMIT 20) r`

// markRefundedSQL records a refund Stripe made. Only a row still waiting for it.
const markRefundedSQL = `UPDATE tb_payments SET status = 'refunded', refunded_cents = amount_cents, stripe_refund_id = NULLIF($2::text, ''),
   updated_at = now() WHERE id = $1::bigint AND status = 'refund_due'`

// refundRefusedSQL records a refund Stripe refused: one more attempt, the
// error code, the next try later, and refund_failed at the cap. $1 the row,
// $2 the code, $3 the cap.
const refundRefusedSQL = `UPDATE tb_payments SET refund_attempts = refund_attempts + 1, refund_error = $2::text,
   refund_next_at = now() + make_interval(hours => 1 << LEAST(refund_attempts, 6)),
   status = CASE WHEN refund_attempts + 1 >= $3::int THEN 'refund_failed' ELSE status END, updated_at = now()
 WHERE id = $1::bigint AND status = 'refund_due'`

// refundAuthKey is the tb_meta key that holds the time Stripe last rejected
// the keys on a refund. The Status tab warns while it is set and refunds wait;
// the next answer from Stripe that is not a key rejection clears it.
const refundAuthKey = "stripe_auth_failed_at"

const (
	markRefundAuthSQL  = `INSERT INTO tb_meta (key, value) VALUES ('` + refundAuthKey + `', now()::text) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`
	clearRefundAuthSQL = `DELETE FROM tb_meta WHERE key = '` + refundAuthKey + `'`
)

// runRefunds gives back the money of rows in refund_due, of one booking or (0)
// of any, while dl has time. The amount is what was taken less what is
// refunded already. The key is per payment row, so a retry after a failure
// reuses the refund the first call made. A refund Stripe already knows
// (made in its dashboard) reaches the row through the charge.refunded event.
// With no keys the rows wait. A row Stripe refuses is set back (see
// refundRefusedSQL) and the run goes on with the next one; any other error
// (Stripe or the database not answering, Stripe rejecting the keys, no time
// left) ends the run, and the
// rest wait for the next one.
func runRefunds(dl deadline, bookingID int64) error {
	keys := loadStripeKeys()
	if !keys.ready() {
		return nil
	}
	var rows []struct {
		ID     int64  `json:"id"`
		Intent string `json:"intent"`
		Amount int64  `json:"amount"`
	}
	if err := dbJSON(refundRowsSQL, &rows, bookingID); err != nil {
		return err
	}
	for _, r := range rows {
		refundID := ""
		if r.Amount > 0 {
			idem, err := idemKey("refund", r.ID, 0)
			if err != nil {
				return err
			}
			refundID, err = stripeRefund(keys, r.Intent, r.Amount, idem, dl)
			if errors.Is(err, errProviderAuth) {
				_ = dbExec(markRefundAuthSQL)
				return err
			}
			if err == nil || errors.Is(err, errProviderRefused) {
				_ = dbExec(clearRefundAuthSQL)
			}
			if err != nil {
				if !errors.Is(err, errProviderRefused) {
					return err
				}
				if err := dbExec(refundRefusedSQL, r.ID, "provider_refused", refundMaxAttempts); err != nil {
					return err
				}
				continue
			}
		}
		if err := dbExec(markRefundedSQL, r.ID, refundID); err != nil {
			return err
		}
	}
	return nil
}

// logRefund writes one warn line for a refund that did not go through: the host
// error code only, never a message.
func logRefund(err error) {
	if err == nil {
		return
	}
	code := "error"
	var he *sdk.HostError
	switch {
	case errors.As(err, &he):
		code = he.Code
	case errors.Is(err, errProviderDown), errors.Is(err, errNoTime):
		code = "provider_unavailable"
	case errors.Is(err, errProviderAuth):
		code = "provider_auth"
	case errors.Is(err, errProviderRefused):
		code = "provider_refused"
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "table-booking refund failed: " + code}, nil)
}

// refundNow asks Stripe for the refunds of a booking after its rows are marked
// refund_due. The state is committed before this runs, so a failure is not the
// caller's: the rows wait as refund_due and the cron retries them.
var refundNow = func(bookingID int64) error {
	logRefund(runRefunds(newDeadline(6*time.Second), bookingID))
	return nil
}
