package main

import "errors"

var errUnmatched = errors.New("no purchase matches the charge")

// refundSQL marks the paid purchase of a fully refunded charge refunded and
// voids what is left of its credits with one new ledger row per kind (never an update).
// $1 payment intent, $2 purchase id from the charge metadata, already checked
// to be this install's (0 = none). The id is used only for a purchase that has
// no payment intent stored, so a purchase with an intent is refunded by that
// intent alone. The status guard makes a replay find nothing. A membership's
// purchase has no credits, so only its status changes.
const refundSQL = `WITH p AS (UPDATE cb_purchases x SET status = 'refunded'
       WHERE x.status = 'paid' AND (x.stripe_payment_intent_id = NULLIF($1::text, '') OR ($2::bigint > 0 AND x.id = $2::bigint AND x.method = 'stripe' AND COALESCE(x.stripe_payment_intent_id, '') = ''))
       RETURNING x.id, x.customer_id),
 r AS (SELECT p.id, p.customer_id, k.kind, COALESCE(sum(k.delta), 0) AS remaining FROM p JOIN cb_credits k ON k.purchase_id = p.id GROUP BY p.id, p.customer_id, k.kind),
 k AS (INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id)
        SELECT customer_id, kind, -remaining, 'refund', id FROM r WHERE remaining > 0 AND customer_id IS NOT NULL RETURNING delta)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM p), 'voided', COALESCE((SELECT -sum(delta) FROM k), 0))`

// refundMetaPurchase is the metadata purchase id a refund may fall back on:
// only when the charge carries this install's marker. Purchase ids repeat on
// every install and sites share one Stripe account, so an unknown marker on
// either side means not ours (stricter than cbMeta.ours).
func refundMetaPurchase(m cbMeta) int64 {
	mine := siteMarker()
	if mine == "" || m.Site != mine {
		return 0
	}
	return m.purchaseID()
}

// applyRefund handles charge.refunded. The outcome is "voided" (unused
// credits were taken back), "refunded" (marked, nothing left to take back),
// "noted" (a partial refund: nothing changes) or "unmatched" (not ours: another
// site's, or no purchase with that intent).
// Stripe is never called: refunds are made in Stripe.
func applyRefund(c chargeInfo) (string, error) {
	if !c.Refunded && c.AmountRefunded < c.Amount {
		return "noted", nil
	}
	var out struct {
		Found  bool  `json:"found"`
		Voided int64 `json:"voided"`
	}
	if err := dbJSON(refundSQL, &out, c.PaymentIntent, refundMetaPurchase(c.Meta)); err != nil {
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
