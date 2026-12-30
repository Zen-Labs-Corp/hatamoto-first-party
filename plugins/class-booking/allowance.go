package main

// allowanceCTEs is the plan side of a hold or quote, pasted into one
// statement. The arguments are SQL expressions (placeholders): cust (customer
// id), units (minutes or days wanted, an int expression), price (full price in
// minor units), step (currency step: 1, or 10 for 3-decimal currencies) and
// mode (hold mode text). kind is 'hour' or 'day', applies 'room' or 'day':
// constants, never input.
//
// pl is the customer's spendable plan (active, period not over), pg its grant
// of that kind, lot the usable lot that expires first (what is left of it, its
// expiry). sp answers use (units taken from the plan; 0 unless the mode is
// online and the plan grants the kind; all of them when the grant is
// unlimited), unlimited, member_price (public price minus the plan's discount)
// and card (what is left to pay for the units not covered). c2 is the
// customer's spend_seq as this statement read it: a statement that spends
// bumps it guarded by that value, so two spends never read the same balance.
func allowanceCTEs(kind, applies, cust, units, price, step, mode string) string {
	return ` pl AS (SELECT ms.id, ms.product_id FROM cb_memberships ms WHERE ms.customer_id = ` + cust + `
          AND ms.status = 'active' AND (ms.current_period_end IS NULL OR ms.current_period_end > now()) ORDER BY ms.id DESC LIMIT 1),
 pg AS (SELECT g.quantity FROM cb_plan_grants g WHERE g.product_id = (SELECT product_id FROM pl) AND g.kind = '` + kind + `'),
 lot AS (SELECT k.purchase_id, sum(k.delta) AS units_left, min(k.expires_at) FILTER (WHERE k.delta > 0) AS expires_at,
           sum(k.delta) FILTER (WHERE k.delta > 0 AND k.reason <> 'cancel') AS units_of
          FROM cb_credits k JOIN cb_purchases lp ON lp.id = k.purchase_id
         WHERE k.customer_id = ` + cust + ` AND k.kind = '` + kind + `' AND lp.membership_id = (SELECT id FROM pl)
         GROUP BY k.purchase_id HAVING sum(k.delta) > 0 AND min(k.expires_at) FILTER (WHERE k.delta > 0) > now()
         ORDER BY 3, 1 LIMIT 1),
 dc AS (SELECT percent FROM cb_discounts WHERE product_id = (SELECT product_id FROM pl) AND applies_to = '` + applies + `' AND ` + mode + `::text = 'online'),
 sp AS (SELECT u.use, u.unlimited, mp.member_price,
          (round(mp.member_price::numeric * (` + units + `::int - u.use) / ` + units + `::int / ` + step + `::int) * ` + step + `::int)::int AS card
        FROM (SELECT CASE WHEN ` + mode + `::text <> 'online' OR NOT EXISTS (SELECT 1 FROM pg) THEN 0
                          WHEN (SELECT quantity FROM pg) IS NULL THEN ` + units + `::int
                          ELSE least(` + units + `::int, COALESCE((SELECT units_left FROM lot), 0)) END AS use,
                     EXISTS (SELECT 1 FROM pg WHERE quantity IS NULL) AS unlimited) u,
             (SELECT (round(` + price + `::numeric * (100 - COALESCE((SELECT percent FROM dc), 0)) / 100 / ` + step + `::int) * ` + step + `::int)::int AS member_price) mp),
 c2 AS (SELECT id, spend_seq FROM cb_customers WHERE id = ` + cust + `)`
}

// allowanceQuoteSQL is the read-only quote of the plan side for the summary
// pages, for kind 'hour'/'day' and applies 'room'/'day' (constants). $1
// customer, $2 units wanted, $3 full price, $4 step. It answers the plan name
// ("" without a spendable plan), units_left and units_of of the lot that
// would be spent, use, member_price, card, percent and the lot's expires_at.
// The statement a hold runs decides again; this one only shows.
func allowanceQuoteSQL(kind, applies string) string {
	return `WITH` + allowanceCTEs(kind, applies, "$1::bigint", "$2", "$3", "$4", "'online'") + `
SELECT jsonb_build_object('plan', COALESCE((SELECT name FROM cb_products WHERE id = (SELECT product_id FROM pl)), ''),
  'units_left', COALESCE((SELECT units_left FROM lot), 0), 'units_of', COALESCE((SELECT units_of FROM lot), 0),
  'use', (SELECT use FROM sp), 'unlimited', (SELECT unlimited FROM sp), 'member_price', (SELECT member_price FROM sp), 'card', (SELECT card FROM sp),
  'percent', COALESCE((SELECT percent FROM dc), 0), 'expires_at', (SELECT expires_at FROM lot))`
}

// moneyStep is the step of a currency's amounts in Stripe: 10 for the
// currencies with three decimals (Stripe takes them in whole hundredths), else 1.
func moneyStep(cur string) int {
	if currencyExp(cur) == 3 {
		return 10
	}
	return 1
}
