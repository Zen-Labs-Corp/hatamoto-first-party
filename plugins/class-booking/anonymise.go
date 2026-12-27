package main

import "strings"

// introUsedFor is pay's introUsedSQL reading the customer in column col
// instead of the argument $2, so one statement can anonymise many rows.
func introUsedFor(col string) string { return strings.ReplaceAll(introUsedSQL, "$2::bigint", col) }

// anonymiseSQL anonymises the customers the CTE body pick selects (one column,
// id): name, address, phone and payment id go, future bookings are cancelled,
// the waitlist, sessions and sign-in links are dropped and an open checkout
// link is cleared. Credits, purchases, memberships, terms acceptances and past
// bookings stay (the finance and legal record) and keep pointing at the
// anonymised row. The names and dates of birth of attendees go with the
// customer: every booking's register marks and attendees (past ones too), the saved attendees
// and, with the waitlist, the attendees of a waitlist entry. The email key stays only when the customer used the intro
// offer, so it cannot be bought again with the same address. The Stripe
// subscriptions are cancelled first (endAccountMemberships).
//
// $1 actor role (” writes no audit row), $2 actor id; the pick uses $3...
func anonymiseSQL(pick string) string {
	return `WITH pick AS (` + pick + `),
 c AS (UPDATE cb_customers x SET email = 'deleted-' || x.id || '@invalid', name = '', phone = NULL, stripe_customer_id = NULL, access_subject = NULL, anonymised_at = now(),
   email_key = CASE WHEN ` + introUsedFor("x.id") + ` THEN x.email_key END
   WHERE x.id IN (SELECT id FROM pick) AND x.anonymised_at IS NULL RETURNING x.id),
 b AS (UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), updated_at = now()
   WHERE customer_id IN (SELECT id FROM c) AND status IN ('held', 'booked') AND starts_at > now() RETURNING id),
 w AS (DELETE FROM cb_waitlist WHERE customer_id IN (SELECT id FROM c) RETURNING id),
 rg AS (DELETE FROM cb_register WHERE booking_id IN (SELECT id FROM cb_bookings WHERE customer_id IN (SELECT id FROM c)) RETURNING id),
 ad AS (DELETE FROM cb_attendees WHERE booking_id IN (SELECT id FROM cb_bookings WHERE customer_id IN (SELECT id FROM c)) RETURNING id),
 sa AS (DELETE FROM cb_saved_attendees WHERE customer_id IN (SELECT id FROM c) RETURNING id),
 a AS (DELETE FROM cb_auth_sessions WHERE customer_id IN (SELECT id FROM c) RETURNING id),
 t AS (DELETE FROM cb_signin_tokens WHERE customer_id IN (SELECT id FROM c) RETURNING id),
 pu AS (UPDATE cb_purchases SET checkout_url = NULL WHERE customer_id IN (SELECT id FROM c) AND checkout_url IS NOT NULL RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id)
   SELECT $1::text, $2::text, 'customer_anonymised', 'customer', id FROM c WHERE $1::text <> '' RETURNING id)
SELECT jsonb_build_object('done', (SELECT count(*) FROM c), 'cancelled', (SELECT count(*) FROM b))`
}

// anonymiseOneSQL anonymises the customer $3.
var anonymiseOneSQL = anonymiseSQL(`SELECT $3::bigint AS id`)

// anonymised is what anonymiseSQL answers.
type anonymised struct {
	Done      int64 `json:"done"`
	Cancelled int64 `json:"cancelled"`
}

// anonymiseCustomer anonymises one customer. role is the staff role for the
// audit row, or ” for a customer deleting their own account (no audit row).
func anonymiseCustomer(id int64, role, actor string) (anonymised, error) {
	var out anonymised
	err := dbJSON(anonymiseOneSQL, &out, role, actor, id)
	return out, err
}
