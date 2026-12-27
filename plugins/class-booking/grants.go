package main

import (
	"errors"
)

// grantPlanSQL grants the plan units of paid invoice $1 once: $2 period start,
// $3 period end (unix seconds; 0 = the membership's current period end). The
// lot is the invoice's purchase. The run row (unique per invoice) is the once
// guard, written under a spend_seq guard read in the same statement, so a
// replay or a parallel delivery grants nothing and the answer is "retry" when
// a race was lost. Per kind with a rollover cap the unused part of the latest
// earlier lot of the membership, up to the cap, moves to the new lot: an
// adjust row on the new lot and one on the old lot, never more than the old
// lot still holds, so the ledger never goes below zero. Unlimited kinds
// (quantity NULL) write no rows. The answer is granted, known (replay), none
// (no paid purchase of a membership for the invoice), no_period or retry.
const grantPlanSQL = `WITH pu AS (SELECT id, customer_id, membership_id FROM cb_purchases
   WHERE stripe_invoice_id = $1::text AND membership_id IS NOT NULL AND status = 'paid'),
 m AS (SELECT ms.id, ms.product_id, ms.customer_id, ms.current_period_end FROM cb_memberships ms WHERE ms.id = (SELECT membership_id FROM pu)),
 pe AS (SELECT COALESCE(CASE WHEN $3::bigint > 0 THEN to_timestamp($3::bigint) END, (SELECT current_period_end FROM m)) AS t),
 seen AS (SELECT 1 FROM cb_grant_runs WHERE invoice_id = $1::text),
 c AS (SELECT id, spend_seq FROM cb_customers WHERE id = (SELECT customer_id FROM m)),
 lc AS (UPDATE cb_customers y SET spend_seq = y.spend_seq + 1 FROM c WHERE y.id = c.id AND y.spend_seq = c.spend_seq
         AND NOT EXISTS (SELECT 1 FROM seen) AND (SELECT t FROM pe) IS NOT NULL RETURNING y.id),
 g AS (INSERT INTO cb_grant_runs (invoice_id, membership_id, purchase_id, period_start, period_end)
        SELECT $1::text, m.id, (SELECT id FROM pu), CASE WHEN $2::bigint > 0 THEN to_timestamp($2::bigint) END, (SELECT t FROM pe)
          FROM m WHERE EXISTS (SELECT 1 FROM lc)
        ON CONFLICT ON CONSTRAINT cb_grant_runs_invoice_key DO NOTHING RETURNING purchase_id, period_end),
 gr AS (SELECT kind, quantity * CASE kind WHEN 'hour' THEN 60 ELSE 1 END AS units,
               rollover_cap * CASE kind WHEN 'hour' THEN 60 ELSE 1 END AS cap
          FROM cb_plan_grants WHERE product_id = (SELECT product_id FROM m) AND quantity IS NOT NULL),
 lots AS (SELECT k.kind, k.purchase_id, sum(k.delta) AS live, sum(k.delta) FILTER (WHERE k.reason <> 'expiry') AS unused,
                 min(k.expires_at) FILTER (WHERE k.delta > 0) AS expires_at
            FROM cb_credits k JOIN cb_purchases lp ON lp.id = k.purchase_id
           WHERE k.customer_id = (SELECT customer_id FROM m) AND lp.membership_id = (SELECT id FROM m)
             AND lp.id < (SELECT id FROM pu) AND k.kind IN ('day', 'hour')
           GROUP BY k.kind, k.purchase_id),
 prev AS (SELECT DISTINCT ON (kind) kind, purchase_id, live, unused, expires_at FROM lots ORDER BY kind, purchase_id DESC),
 cr AS (SELECT gr.kind, prev.purchase_id AS old_purchase, prev.expires_at AS old_expires, greatest(prev.live, 0) AS live,
               CASE WHEN gr.cap IS NULL THEN 0 ELSE least(gr.cap, greatest(prev.unused, 0)) END AS carry
          FROM gr JOIN prev ON prev.kind = gr.kind),
 k AS (INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
        SELECT (SELECT customer_id FROM m), gr.kind, gr.units, 'purchase', g.purchase_id, g.period_end FROM g, gr
        UNION ALL SELECT (SELECT customer_id FROM m), cr.kind, cr.carry, 'adjust', g.purchase_id, g.period_end FROM g, cr WHERE cr.carry > 0
        UNION ALL SELECT (SELECT customer_id FROM m), cr.kind, -least(cr.carry, cr.live), 'adjust', cr.old_purchase, cr.old_expires
                    FROM g, cr WHERE least(cr.carry, cr.live) > 0
        RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM g) THEN 'granted' WHEN EXISTS (SELECT 1 FROM seen) THEN 'known'
  WHEN NOT EXISTS (SELECT 1 FROM pu) THEN 'none' WHEN (SELECT t FROM pe) IS NULL THEN 'no_period' ELSE 'retry' END)`

var errGrantBusy = errors.New("grant lost its races")

// grantPlan grants the plan units of a paid invoice once. It repeats the
// statement while it loses a race; a database error or too many lost races is
// an error, the webhook answers 5xx and Stripe delivers the event again (the
// invoice statement is idempotent).
func grantPlan(in invoiceInfo) error {
	for range bookTries {
		var out struct {
			Reason string `json:"reason"`
		}
		if err := dbJSON(grantPlanSQL, &out, in.ID, in.PeriodStart, in.PeriodEnd); err != nil {
			return err
		}
		switch out.Reason {
		case "retry":
			continue
		case "no_period":
			logStep("grant", errors.New("invoice has no period"))
		}
		return nil
	}
	return errGrantBusy
}
