package main

import "time"

// The upkeep steps of pay, run by maintain after the timetable.

// pruneWebhookSQL forgets the Stripe event ids older than 90 days, a batch at
// a time (Stripe does not resend after three days; the ids only guard replays).
const pruneWebhookSQL = `DELETE FROM cb_webhook_events WHERE id IN
 (SELECT id FROM cb_webhook_events WHERE received_at < now() - interval '90 days' ORDER BY received_at LIMIT 1000)`

// expireCreditsSQL writes one 'expiry' row for each lot (purchase) and kind whose
// earliest credit has expired and that still has something left. The ledger
// is only appended to: after the row the lot sums to 0, and a credit that
// comes back to an expired lot is expired again by the next run.
const expireCreditsSQL = `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id)
 SELECT customer_id, kind, -sum(delta), 'expiry', purchase_id FROM cb_credits
  WHERE purchase_id IS NOT NULL GROUP BY customer_id, purchase_id, kind
 HAVING sum(delta) > 0 AND min(expires_at) FILTER (WHERE delta > 0) <= now() LIMIT 500`

// staleProductsSQL lists up to five active products whose Stripe Price is
// missing or was made for another price.
const staleProductsSQL = `SELECT COALESCE(jsonb_agg(` + productJSON + ` ORDER BY p.id), '[]'::jsonb) FROM
 (SELECT pr.* FROM cb_products pr WHERE pr.active AND (pr.stripe_price_id IS NULL OR pr.stripe_price_key <> (` + priceKeySQL + `)) ORDER BY pr.id LIMIT 5) p`

func pruneWebhookEvents() {
	if err := dbExec(pruneWebhookSQL); err != nil {
		logStep("prune events", err)
	}
}

func expireCredits() {
	if err := dbExec(expireCreditsSQL); err != nil {
		logStep("expire credits", err)
	}
}

// resyncProducts catches Stripe up with products an owner saved while Stripe
// was down. It does nothing, silently, without keys, and never starts a call
// the budget (until) cannot finish.
func resyncProducts(over func() bool, until time.Time) {
	cfg, err := loadStripeConfig()
	if err != nil {
		logStep("resync stripe", err)
		return
	}
	if !cfg.ready() {
		return
	}
	ensureStripeMode(cfg)
	var stale []product
	if err := dbJSON(staleProductsSQL, &stale); err != nil {
		logStep("resync list", err)
		return
	}
	for _, p := range stale {
		dl := deadline(until)
		if over() || dl.left() < minCallLeftMS {
			return
		}
		if _, err := syncProduct(cfg, p, dl); err != nil {
			logStep("resync product", err)
		}
	}
}
