package main

import (
	"errors"

	"hatamoto.dev/sdk"
)

// refundBatch is the most rows one runRefunds call gives back.
const refundBatch = 20

// refundRowsSQL lists the rows to give back: money that was taken (it has a
// payment intent) and not yet returned. $1 is one booking, or 0 for any.
const refundRowsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'intent', stripe_intent_id, 'amount', amount_cents - refunded_cents)
   ORDER BY id), '[]'::jsonb)
 FROM (SELECT id, stripe_intent_id, amount_cents, refunded_cents FROM sbk_payments
   WHERE status = 'refund_due' AND stripe_intent_id IS NOT NULL AND ($1::bigint = 0 OR booking_id = $1::bigint)
   ORDER BY id LIMIT 20) r`

// markRefundedSQL records a refund Stripe made. Only a row still waiting for it.
const markRefundedSQL = `UPDATE sbk_payments SET status = 'refunded', refunded_cents = amount_cents, stripe_refund_id = NULLIF($2::text, ''),
   updated_at = now() WHERE id = $1::bigint AND status = 'refund_due'`

// runRefunds gives back the money of rows in refund_due, of one booking or (0)
// of any, while dl has time. The amount is what was taken less what is
// refunded already. The key is per payment row, so a retry after a failure
// reuses the refund the first call made. A refund Stripe already knows
// (made in its dashboard) reaches the row through the charge.refunded event.
// With no keys the rows wait. The first error ends the run; the rest wait for
// the next one.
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
			var err error
			if refundID, err = stripeRefund(keys, r.Intent, r.Amount, idemKey("refund", r.ID, 0), dl); err != nil {
				return err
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
	case errors.Is(err, errProviderRefused):
		code = "provider_refused"
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "service-booking refund failed: " + code}, nil)
}
