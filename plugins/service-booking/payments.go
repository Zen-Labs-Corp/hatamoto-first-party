package main

import "time"

// holdSlack is how long past the Checkout session a hold and its cells are
// kept, so a payment made in the last minute still finds its time.
const holdSlack = 2 * time.Minute

// startPaySQL begins the payment of a held booking in ONE statement. It is
// guarded on a held booking whose hold is live, whose payment mode is $2 and
// that has no paid or saved row of that kind yet. It reads the attempt (the
// rows of that kind so far) and the newest pending row whose session still has
// more than five minutes to run. When there is no such open session it also
// extends the hold and its cells to $3 and records the client's agreement
// (the policy tick, and for a card the fee). $1 the booking id, $2 the kind
// (the booking's payment mode), $3 the new end of the hold.
const startPaySQL = `WITH b AS (SELECT b.id, b.ref, b.hold_id, b.stripe_customer_id, b.currency,
     CASE WHEN b.payment_mode = 'deposit' THEN b.deposit_cents ELSE b.noshow_fee_cents END AS cents
   FROM sbk_bookings b JOIN sbk_holds h ON h.id = b.hold_id AND h.expires_at > now()
   WHERE b.id = $1::bigint AND b.status = 'held' AND b.payment_mode = $2::text
     AND NOT EXISTS (SELECT 1 FROM sbk_payments p WHERE p.booking_id = b.id AND p.kind = $2::text AND p.status IN ('paid', 'saved'))
   FOR UPDATE OF b),
 n AS (SELECT count(*) AS n FROM sbk_payments p, b WHERE p.booking_id = b.id AND p.kind = $2::text),
 o AS (SELECT p.id FROM sbk_payments p, b WHERE p.booking_id = b.id AND p.kind = $2::text AND p.status = 'pending'
   AND p.session_expires_at > now() + interval '5 minutes' ORDER BY p.id DESC LIMIT 1),
 hx AS (UPDATE sbk_holds SET expires_at = GREATEST(expires_at, $3::timestamptz) FROM b
   WHERE sbk_holds.id = b.hold_id AND NOT EXISTS (SELECT 1 FROM o) RETURNING 1),
 cx AS (UPDATE sbk_cells SET expires_at = GREATEST(expires_at, $3::timestamptz) FROM b
   WHERE sbk_cells.hold_id = b.hold_id AND sbk_cells.booking_id IS NULL AND NOT EXISTS (SELECT 1 FROM o) RETURNING 1),
 ag AS (UPDATE sbk_bookings SET policy_accepted_at = COALESCE(policy_accepted_at, now()),
     fee_agreed_at = CASE WHEN $2::text = 'card' THEN COALESCE(fee_agreed_at, now()) ELSE fee_agreed_at END, updated_at = now()
   FROM b WHERE sbk_bookings.id = b.id AND NOT EXISTS (SELECT 1 FROM o) RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM b), 'attempt', (SELECT n FROM n), 'open', EXISTS (SELECT 1 FROM o),
  'ref', (SELECT ref FROM b), 'customer', (SELECT stripe_customer_id FROM b), 'currency', (SELECT currency FROM b),
  'cents', (SELECT cents FROM b), 'extended', (SELECT count(*) FROM hx))`

// payStart is what startPay read.
type payStart struct {
	Found    bool    `json:"found"`    // false: not held, lapsed, other mode or already paid
	Attempt  int     `json:"attempt"`  // earlier rows of the kind: the idempotency key's number
	Open     bool    `json:"open"`     // a session is open: nothing was extended
	Ref      string  `json:"ref"`      // the booking ref
	Customer *string `json:"customer"` // the Stripe customer, nil when none
	Currency string  `json:"currency"`
	Cents    int64   `json:"cents"` // the deposit, or the no-show fee for a card booking
}

// startPay runs startPaySQL for the held booking.
func startPay(bookingID int64, kind string, until time.Time) (payStart, error) {
	var out payStart
	err := dbJSON(startPaySQL, &out, bookingID, kind, until.UTC().Format(time.RFC3339))
	return out, err
}

// recordSessionSQL stores the pending row of a Checkout session. A second
// record of the same session (the same idempotency key answers the same
// session) changes nothing.
const recordSessionSQL = `INSERT INTO sbk_payments (booking_id, kind, method, stripe_session_id, checkout_url, session_expires_at,
   amount_cents, currency, status)
 VALUES ($1::bigint, $2::text, 'card', $3::text, $4::text, $5::timestamptz, $6::bigint, $7::text, 'pending')
 ON CONFLICT ON CONSTRAINT sbk_payments_session_key DO NOTHING`

// recordSession stores the pending row of a session just created. The amount is
// 0 for a card (nothing is charged when the card is saved).
func recordSession(bookingID int64, kind, sessionID, url string, exp time.Time, amount int64, cur string) error {
	return dbExec(recordSessionSQL, bookingID, kind, sessionID, url, exp.UTC().Format(time.RFC3339), amount, cur)
}

// setCustomer keeps the first Stripe customer of a booking.
func setCustomer(bookingID int64, cus string) error {
	return dbExec(`UPDATE sbk_bookings SET stripe_customer_id = $2::text, updated_at = now() WHERE id = $1::bigint AND stripe_customer_id IS NULL`,
		bookingID, cus)
}
