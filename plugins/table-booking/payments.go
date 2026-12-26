package main

import "time"

// holdSlack is how long past the Checkout session a hold and its claims are
// kept, so a payment made in the last minute still finds its table.
const holdSlack = 2 * time.Minute

const (
	// payMaxSessions is how many Checkout sessions of one kind a booking may open.
	payMaxSessions = "3"
	// payMaxHold is how long after its hold began a booking may still open one.
	payMaxHold = "60 minutes"
)

// startPaySQL begins the payment of a held booking in ONE statement. It is
// guarded on a held booking with saved details whose hold is live, whose pay
// kind is $2 and that has no paid or saved row of that kind yet. It reads the
// attempt (the rows of that kind so far) and the newest pending row whose
// session still has more than five minutes to run. When there is no such open
// session it also extends the hold and its claims to $3, records the guest's
// agreement to a fee (guarantee) and, for a prepaid experience, stores the
// chosen price ($4 option label, $5 per guest, $6 total, computed by the
// caller from the published entry). A guest with no open session cannot start
// another after payMaxSessions sessions of the kind or when the hold began more
// than payMaxHold ago ($7, the counts a prepaid plan was priced from as a json
// array, must equal the booking's stored counts, or nothing starts: they were
// overwritten since the plan was made; null = not priced from counts): repeating the request would otherwise keep a table
// blocked, and open Stripe sessions, without ever paying. $1 the booking id,
// $2 the pay kind, $3 the new end of the hold.
const startPaySQL = `WITH b AS (SELECT b.id, b.hold_id, b.stripe_customer_id, b.currency,
     CASE b.pay_kind WHEN 'guarantee' THEN b.noshow_fee_cents WHEN 'prepaid' THEN $6::bigint - b.gift_cents ELSE b.pay_cents - b.gift_cents END AS cents
   FROM tb_bookings b JOIN tb_holds h ON h.id = b.hold_id AND h.expires_at > now()
   WHERE b.id = $1::bigint AND b.status = 'held' AND b.details_saved_at IS NOT NULL AND b.pay_kind = $2::text
     AND ($7::jsonb IS NULL OR b.party_options = $7::jsonb)
     AND NOT EXISTS (SELECT 1 FROM tb_payments p WHERE p.booking_id = b.id AND p.kind = $2::text AND p.status IN ('paid', 'saved'))
     AND (EXISTS (SELECT 1 FROM tb_payments p WHERE p.booking_id = b.id AND p.kind = $2::text AND p.status = 'pending'
         AND p.session_expires_at > now() + interval '5 minutes')
       OR ((SELECT count(*) FROM tb_payments p WHERE p.booking_id = b.id AND p.kind = $2::text) < ` + payMaxSessions + `
         AND h.created_at > now() - interval '` + payMaxHold + `'))
   FOR UPDATE OF b),
 n AS (SELECT count(*) AS n FROM tb_payments p, b WHERE p.booking_id = b.id AND p.kind = $2::text),
 o AS (SELECT p.id FROM tb_payments p, b WHERE p.booking_id = b.id AND p.kind = $2::text AND p.status = 'pending'
   AND p.session_expires_at > now() + interval '5 minutes' ORDER BY p.id DESC LIMIT 1),
 hx AS (UPDATE tb_holds SET expires_at = GREATEST(expires_at, $3::timestamptz) FROM b
   WHERE tb_holds.id = b.hold_id AND NOT EXISTS (SELECT 1 FROM o) RETURNING 1),
 cx AS (UPDATE tb_table_claims SET expires_at = GREATEST(expires_at, $3::timestamptz) FROM b
   WHERE tb_table_claims.hold_id = b.hold_id AND tb_table_claims.booking_id IS NULL AND NOT EXISTS (SELECT 1 FROM o) RETURNING 1),
 ag AS (UPDATE tb_bookings SET fee_agreed_at = CASE WHEN $2::text = 'guarantee' THEN COALESCE(fee_agreed_at, now()) ELSE fee_agreed_at END,
     price_option = CASE WHEN $2::text = 'prepaid' THEN $4::text ELSE price_option END,
     per_guest_cents = CASE WHEN $2::text = 'prepaid' THEN $5::bigint ELSE per_guest_cents END,
     pay_cents = CASE WHEN $2::text = 'prepaid' THEN $6::bigint ELSE pay_cents END, pay_started_at = now(), updated_at = now()
   FROM b WHERE tb_bookings.id = b.id AND NOT EXISTS (SELECT 1 FROM o) RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM b), 'attempt', (SELECT n FROM n), 'open', EXISTS (SELECT 1 FROM o),
  'customer', (SELECT stripe_customer_id FROM b), 'currency', (SELECT currency FROM b),
  'cents', (SELECT cents FROM b), 'extended', (SELECT count(*) FROM hx))`

// payStart is what startPay read.
type payStart struct {
	Found    bool    `json:"found"`    // false: not held, lapsed, other kind, no details or already paid
	Attempt  int     `json:"attempt"`  // earlier rows of the kind: the idempotency key's number
	Open     bool    `json:"open"`     // a session is open: nothing was extended
	Customer *string `json:"customer"` // the Stripe customer, nil when none
	Currency string  `json:"currency"`
	Cents    int64   `json:"cents"` // the amount to pay, or the no-show fee for a guarantee
}

// startPay runs startPaySQL for the held booking. plan is the prepaid price
// chosen on the pay step (ignored for the other kinds).
func startPay(bookingID int64, kind string, until time.Time, plan payPlan) (payStart, error) {
	var out payStart
	err := dbJSON(startPaySQL, &out, bookingID, kind, until.UTC().Format(time.RFC3339), plan.Option, plan.PerGuest, plan.PayCents, plan.countsJSON())
	return out, err
}

// recordSessionSQL stores the pending row of a Checkout session. A second
// record of the same session (the same idempotency key answers the same
// session) changes nothing.
const recordSessionSQL = `INSERT INTO tb_payments (booking_id, kind, stripe_session_id, checkout_url, session_expires_at, amount_cents, currency, status)
 VALUES ($1::bigint, $2::text, $3::text, $4::text, $5::timestamptz, $6::bigint, $7::text, 'pending')
 ON CONFLICT ON CONSTRAINT tb_payments_session_key DO NOTHING`

// recordSession stores the pending row of a session just created. The amount is
// 0 for a guarantee (nothing is charged when the card is saved).
func recordSession(bookingID int64, kind, sessionID, url string, exp time.Time, amount int64, cur string) error {
	return dbExec(recordSessionSQL, bookingID, kind, sessionID, url, exp.UTC().Format(time.RFC3339), amount, cur)
}

// setCustomerSQL keeps the first Stripe customer of a booking.
const setCustomerSQL = `UPDATE tb_bookings SET stripe_customer_id = $2::text, updated_at = now() WHERE id = $1::bigint AND stripe_customer_id IS NULL`

func setCustomer(bookingID int64, cus string) error {
	return dbExec(setCustomerSQL, bookingID, cus)
}
