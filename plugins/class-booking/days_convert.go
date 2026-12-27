package main

import (
	"time"
)

// daysConvertSQL turns the N held days of a pending hold into booked days in
// one statement, all or none: paid with day credits (use 'credit') or owed at
// the desk (use 'desk'). $1 purchase (the hold), $2 customer, $3 use, $4
// whether the desk is allowed, $5 terms version.
//
// The places are already held (days_hold.go), so claim_seq and capacity are not
// touched. Credits follow bookSQL's spend rule: spend_seq of the customer is
// bumped guarded by the value read, so two statements that spend the same lots
// cannot both pass. The lots are those of kind:day products with something
// left; every lot is expanded to one row per credit left, earliest expiry first,
// and paired in order with the dates, earliest first. A credit that expires
// before its date, or fewer credits than dates, is no_payment and nothing
// changes. The booked mail is queued once, for the first booking.
//
// Only the days paid by card (source card, allowance_used 0) are paid with
// credits or left to the desk; a day the plan covers is booked with them and
// keeps its source and its plan spend.
//
// The hold purchase is locked first (pl): a Stripe grant of the same hold
// updates that row, so one of the two waits for the other and then finds the
// purchase no longer pending. Both updates re-check what they changed: a
// booking must still be held by this hold, the purchase still pending.
//
// Reasons: ok, retry, closed, terms, no_payment.
const daysConvertSQL = `WITH pu AS (SELECT id, product_id FROM cb_purchases WHERE id = $1::bigint AND customer_id = $2::bigint AND status = 'pending'),
 c AS (SELECT id, spend_seq FROM cb_customers WHERE id = $2::bigint AND anonymised_at IS NULL),
 bk AS (SELECT b.id, b.starts_at, b.source = 'card' AND b.allowance_used = 0 AS card,
           row_number() OVER (PARTITION BY (b.source = 'card' AND b.allowance_used = 0) ORDER BY b.starts_at, b.id) AS rn
         FROM cb_bookings b JOIN cb_sessions s ON s.id = b.session_id
         WHERE b.purchase_id = $1::bigint AND b.customer_id = $2::bigint AND b.status = 'held' AND b.hold_expires_at > now() AND s.kind = 'day'
           AND EXISTS (SELECT 1 FROM pu)),
 pl AS MATERIALIZED (SELECT id FROM cb_purchases WHERE id = $1::bigint AND status = 'pending' FOR UPDATE),
 tot AS (SELECT count(*) AS n FROM cb_bookings WHERE purchase_id = $1::bigint),
 lots AS (SELECT k.purchase_id, min(k.expires_at) FILTER (WHERE k.delta > 0) AS expires_at, sum(k.delta)::int AS left_n
     FROM cb_credits k JOIN cb_purchases lp ON lp.id = k.purchase_id JOIN cb_products pr ON pr.id = lp.product_id
    WHERE k.customer_id = $2::bigint AND k.kind = 'session' AND lp.status IS DISTINCT FROM 'refunded' AND pr.applies_to = 'kind:day'
    GROUP BY k.purchase_id HAVING sum(k.delta) > 0),
 units AS (SELECT l.purchase_id, l.expires_at, row_number() OVER (ORDER BY l.expires_at NULLS LAST, l.purchase_id, g) AS un
     FROM lots l CROSS JOIN LATERAL generate_series(1, l.left_n) g),
 tgt AS (SELECT bk.id, bk.starts_at, bk.card, u.purchase_id AS lot, u.expires_at FROM bk LEFT JOIN units u ON bk.card AND u.un = bk.rn),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM pu) OR NOT EXISTS (SELECT 1 FROM c) OR NOT EXISTS (SELECT 1 FROM bk) OR (SELECT count(*) FROM bk) <> (SELECT n FROM tot) THEN 'closed'
    WHEN NOT EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = $2::bigint AND t.version = $5::int) THEN 'terms'
    WHEN $3::text = 'desk' AND NOT $4::boolean THEN 'no_payment'
    WHEN $3::text = 'credit' AND EXISTS (SELECT 1 FROM tgt WHERE card AND (lot IS NULL OR (expires_at IS NOT NULL AND expires_at <= starts_at))) THEN 'no_payment'
    WHEN $3::text NOT IN ('credit', 'desk') THEN 'no_payment'
    ELSE 'ok' END AS reason),
 lc AS (UPDATE cb_customers y SET spend_seq = y.spend_seq + 1, last_seen_at = now() FROM c
         WHERE y.id = c.id AND y.spend_seq = c.spend_seq AND $3::text = 'credit' AND (SELECT reason FROM why) = 'ok' AND EXISTS (SELECT 1 FROM pl) RETURNING y.id),
 go AS (SELECT 1 WHERE (SELECT reason FROM why) = 'ok' AND EXISTS (SELECT 1 FROM pl) AND ($3::text = 'desk' OR EXISTS (SELECT 1 FROM lc))),
 up AS (UPDATE cb_bookings b SET status = 'booked',
          source = CASE WHEN NOT tgt.card THEN b.source WHEN $3::text = 'credit' THEN 'credit' ELSE 'desk' END,
          purchase_id = CASE WHEN tgt.card AND $3::text = 'credit' THEN tgt.lot END,
          desk_product_id = CASE WHEN tgt.card AND $3::text = 'desk' THEN (SELECT product_id FROM pu) END,
          hold_expires_at = NULL, updated_at = now()
         FROM tgt WHERE b.id = tgt.id AND b.status = 'held' AND b.purchase_id = $1::bigint AND EXISTS (SELECT 1 FROM go) RETURNING b.id, b.purchase_id, tgt.expires_at, tgt.card),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
         SELECT $2::bigint, -1, 'booking', up.purchase_id, up.id, up.expires_at FROM up WHERE up.card AND $3::text = 'credit' RETURNING id),
 pe AS (UPDATE cb_purchases SET status = 'expired', checkout_url = NULL WHERE id = $1::bigint AND status = 'pending' AND EXISTS (SELECT 1 FROM up) RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'booked', min(up.id) FROM up HAVING count(*) > 0
         ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM up) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END,
  'booked', (SELECT count(*) FROM up))`

// holdConverted is what daysConvertSQL answers.
type holdConverted struct {
	Reason string `json:"reason"`
	Booked int    `json:"booked"`
}

// convertHold runs daysConvertSQL until it does not lose a race to another
// spend of the customer ("retry"); after bookTries the answer is "busy". use is
// "credit" or "desk".
func convertHold(purchase, customer int64, use string, s settings) (holdConverted, error) {
	for range bookTries {
		var res holdConverted
		if err := dbJSON(daysConvertSQL, &res, purchase, customer, use, s.PayAtDesk, s.TermsVersion); err != nil {
			return holdConverted{}, err
		}
		if res.Reason != "retry" {
			return res, nil
		}
	}
	return holdConverted{Reason: "busy"}, nil
}

// openCheckoutIDSQL is the Stripe session of the hold $1, null when none.
const openCheckoutIDSQL = `SELECT to_jsonb((SELECT stripe_checkout_id FROM cb_purchases WHERE id = $1::bigint AND stripe_checkout_id IS NOT NULL))`

// expireHoldCheckout asks Stripe to end the Checkout of a hold that was paid
// another way. Best effort: a paid session cannot be expired and an error only
// leaves the link to lapse on its own.
func expireHoldCheckout(id string) {
	cfg, err := loadStripeConfig()
	if err != nil || !cfg.ready() || !stripeIDRe.MatchString(id) {
		return
	}
	if err := stripeExpireSession(cfg, id, newDeadline(5*time.Second)); err != nil {
		logStep("daycheckout expire", err)
	}
}
