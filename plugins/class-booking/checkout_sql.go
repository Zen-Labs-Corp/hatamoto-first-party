package main

import "time"

// startCheckoutSQL decides and records the start of a purchase in one
// statement: the product row (price, snapshot), the intro rule, the session
// rules of book, the hold of a place and the pending purchase. Args: $1
// product, $2 customer, $3 session (0 = none, a purchase without a class), $4
// hold minutes, $5 terms version, $6 the first moment a session cannot be
// booked yet, $7 the category of the session's class ("" when unknown).
//
// The hold gives a place away, so it follows book's capacity rule: it bumps
// cb_sessions.claim_seq guarded by the value it read and re-checks the
// capacity on the row it updates; a lost race inserts nothing and the answer
// is "retry". It spends no credit, so it leaves spend_seq alone.
//
// Reasons, in order: product (missing, archived, room, not synced for the
// current price, or not covering the class of the session), closed (customer missing or anonymised), open (this
// customer already holds the session with a Checkout that has not expired:
// the link is returned; checked before intro because the customer's own
// pending intro purchase makes the intro "used"), intro, closed (session),
// terms, already, full, ok.
const startCheckoutSQL = `WITH pr AS (SELECT id, kind, credits, validity_days, price_cents, currency, stripe_price_id, stripe_price_key, applies_to
              FROM cb_products pr WHERE pr.id = $1::bigint AND pr.active AND pr.applies_to NOT LIKE 'room:%'),
 c AS (SELECT id, email, CASE WHEN stripe_customer_mode = (SELECT mode FROM cb_stripe_state) THEN stripe_customer_id END AS stripe_customer_id, signed_in_at FROM cb_customers WHERE id = $2::bigint AND anonymised_at IS NULL),
 intro AS (SELECT ` + introUsedSQL + ` AS used),
 s AS (SELECT s.id, s.kind, s.starts_at, s.ends_at, s.capacity, s.claim_seq, s.status, ` + spacesLeftExpr + ` AS spaces_left FROM cb_sessions s WHERE s.id = $3::bigint),
 open AS (SELECT p.id, p.checkout_url FROM cb_purchases p JOIN cb_bookings b ON b.purchase_id = p.id
           WHERE $3::bigint > 0 AND b.session_id = $3::bigint AND b.customer_id = $2::bigint AND b.status = 'held'
             AND p.status = 'pending' AND p.checkout_url IS NOT NULL AND p.checkout_expires_at > now() LIMIT 1),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM pr) THEN 'product'
    WHEN NOT EXISTS (SELECT 1 FROM c) THEN 'closed'
    WHEN (SELECT stripe_price_id FROM pr) IS NULL OR (SELECT stripe_price_key FROM pr) <> (SELECT ` + priceKeySQL + ` FROM pr) THEN 'product'
    WHEN $3::bigint > 0 AND (CASE WHEN (SELECT kind FROM s) = 'day' THEN (SELECT applies_to FROM pr) <> 'kind:day'
      ELSE (SELECT applies_to FROM pr) <> 'all' AND ($7::text = '' OR (SELECT applies_to FROM pr) <> 'category:' || $7::text) END) THEN 'product'
    WHEN EXISTS (SELECT 1 FROM open) THEN 'open'
    WHEN (SELECT kind FROM pr) = 'intro' AND ((SELECT signed_in_at FROM c) IS NULL OR (SELECT used FROM intro)) THEN 'intro'
    WHEN $3::bigint > 0 AND (NOT EXISTS (SELECT 1 FROM s) OR (SELECT status FROM s) <> 'scheduled' OR (SELECT starts_at FROM s) <= now()
      OR (SELECT starts_at FROM s) >= $6::timestamptz) THEN 'closed'
    WHEN $3::bigint > 0 AND NOT EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = $2::bigint AND t.version = $5::int) THEN 'terms'
    WHEN $3::bigint > 0 AND EXISTS (SELECT 1 FROM cb_bookings a WHERE a.session_id = $3::bigint AND a.customer_id = $2::bigint AND a.status IN ('held', 'booked')) THEN 'already'
    WHEN $3::bigint > 0 AND (SELECT spaces_left FROM s) < 1 THEN 'full'
    ELSE 'ok' END AS reason),
 ls AS (UPDATE cb_sessions x SET claim_seq = x.claim_seq + 1 FROM s WHERE $3::bigint > 0 AND x.id = s.id AND x.claim_seq = s.claim_seq
    AND x.capacity > s.capacity - s.spaces_left AND (SELECT reason FROM why) = 'ok' RETURNING x.id),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, credits, validity_days)
    SELECT $2::bigint, pr.id, pr.price_cents, pr.currency, 'stripe', 'pending', pr.credits, pr.validity_days FROM pr
    WHERE (SELECT reason FROM why) = 'ok' AND ($3::bigint = 0 OR EXISTS (SELECT 1 FROM ls)) RETURNING id),
 b AS (INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, first_class, status, source, purchase_id, hold_expires_at)
    SELECT s.id, $2::bigint, s.starts_at, s.ends_at,
      NOT EXISTS (SELECT 1 FROM cb_bookings o WHERE o.customer_id = $2::bigint AND o.status IN ('booked', 'attended', 'no_show')),
      'held', 'card', p.id, now() + make_interval(mins => $4::int + 5)
    FROM s, p WHERE $3::bigint > 0 RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM p) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END,
  'purchase_id', (SELECT id FROM p), 'booking_id', (SELECT id FROM b), 'open_url', (SELECT checkout_url FROM open),
  'kind', (SELECT kind FROM pr), 'price_id', (SELECT stripe_price_id FROM pr), 'email', (SELECT email FROM c),
  'stripe_customer', (SELECT stripe_customer_id FROM c))`

// checkoutStart is what startCheckoutSQL answers. Reason is one of ok,
// product, closed, open, intro, terms, already, full, or (from
// startCheckout) busy.
type checkoutStart struct {
	Reason         string `json:"reason"`
	PurchaseID     int64  `json:"purchase_id"`
	BookingID      int64  `json:"booking_id"`
	OpenURL        string `json:"open_url"`
	Kind           string `json:"kind"`
	PriceID        string `json:"price_id"`
	Email          string `json:"email"`
	StripeCustomer string `json:"stripe_customer"`
}

// startCheckout runs startCheckoutSQL until it does not lose a race to a
// concurrent booking. After bookTries tries the answer is "busy".
func startCheckout(productID, customerID, sessionID int64, category string, s settings) (checkoutStart, error) {
	for range bookTries {
		var res checkoutStart
		err := dbJSON(startCheckoutSQL, &res, productID, customerID, sessionID, s.HoldMinutes, s.TermsVersion,
			opensBefore(s, now()).UTC().Format(time.RFC3339), category)
		if err != nil {
			if sessionID > 0 && lostToActiveBooking(err, activeBookingSQL, sessionID, customerID) {
				return checkoutStart{Reason: "already"}, nil
			}
			return checkoutStart{}, err
		}
		if res.Reason != "retry" {
			return res, nil
		}
	}
	return checkoutStart{Reason: "busy"}, nil
}

// storeCheckoutSQL records the Stripe session of a pending purchase ($1) and
// the link to print: $2 session id, $3 URL, $4 expiry.
const storeCheckoutSQL = `UPDATE cb_purchases SET stripe_checkout_id = $2::text, checkout_url = $3::text, checkout_expires_at = $4::timestamptz WHERE id = $1::bigint AND status = 'pending'`

// releasePurchaseSQL gives a pending purchase ($1) up: it expires, its link
// is forgotten and its held booking is cancelled (without a hold time, so a
// late payment never rebooks it). ids are the cancelled bookings that spent
// plan units.
const releasePurchaseSQL = `WITH p AS (UPDATE cb_purchases SET status = 'expired', checkout_url = NULL WHERE id = $1::bigint AND status = 'pending' RETURNING id),
 b AS (UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), updated_at = now(), hold_expires_at = NULL
        WHERE purchase_id = $1::bigint AND status = 'held' AND EXISTS (SELECT 1 FROM p) RETURNING id, allowance_used)
SELECT jsonb_build_object('released', EXISTS (SELECT 1 FROM p), 'bookings', (SELECT count(*) FROM b),
  'ids', COALESCE((SELECT jsonb_agg(id) FROM b WHERE allowance_used > 0), '[]'::jsonb))`

// releasePurchase runs releasePurchaseSQL for purchase id and gives the plan
// units of the bookings it cancelled back (allowance_return.go).
func releasePurchase(id int64) error {
	var out struct {
		IDs []int64 `json:"ids"`
	}
	err := dbJSON(releasePurchaseSQL, &out, id)
	returnAllowances(out.IDs)
	return err
}
