package main

import "errors"

var errUnmatched = errors.New("no purchase matches the charge")

// refundSQL marks the paid purchase of a fully refunded charge refunded and
// voids what is left of its credits with one new ledger row (never an update).
// $1 payment intent, $2 purchase id from the charge metadata (0 = none). The
// status guard makes a replay find nothing. A membership's purchase has no
// credits, so only its status changes.
const refundSQL = `WITH p AS (UPDATE cb_purchases x SET status = 'refunded'
       WHERE x.status = 'paid' AND (x.stripe_payment_intent_id = NULLIF($1::text, '') OR ($2::bigint > 0 AND x.id = $2::bigint AND x.method = 'stripe'))
       RETURNING x.id, x.customer_id),
 r AS (SELECT p.id, p.customer_id, COALESCE(sum(k.delta), 0) AS remaining FROM p LEFT JOIN cb_credits k ON k.purchase_id = p.id GROUP BY p.id, p.customer_id),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id)
        SELECT customer_id, -remaining, 'refund', id FROM r WHERE remaining > 0 AND customer_id IS NOT NULL RETURNING delta)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM p), 'voided', COALESCE((SELECT -sum(delta) FROM k), 0))`

// applyRefund handles charge.refunded. The outcome is "voided" (unused
// credits were taken back), "refunded" (marked, nothing left to take back),
// "noted" (a partial refund: nothing changes) or "unmatched" (not ours).
// Stripe is never called: refunds are made in Stripe.
func applyRefund(c chargeInfo) (string, error) {
	if !c.Refunded && c.AmountRefunded < c.Amount {
		return "noted", nil
	}
	var out struct {
		Found  bool  `json:"found"`
		Voided int64 `json:"voided"`
	}
	if err := dbJSON(refundSQL, &out, c.PaymentIntent, c.Meta.purchaseID()); err != nil {
		return "", err
	}
	switch {
	case !out.Found:
		logStep("refund unmatched", errUnmatched)
		return "unmatched", nil
	case out.Voided > 0:
		return "voided", nil
	}
	return "refunded", nil
}
