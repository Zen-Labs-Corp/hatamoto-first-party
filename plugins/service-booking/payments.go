package main

import "time"

// holdSlack is how long past the Checkout session a hold and its cells are
// kept, so a payment made in the last minute still finds its time.
const holdSlack = 2 * time.Minute

const (
	// payMaxSessions is how many Checkout sessions of one kind a booking may open.
	payMaxSessions = "3"
	// payMaxHold is how long after its hold began a booking may still open one.
	payMaxHold = "60 minutes"
)

// startPaySQL begins the payment of a held booking in ONE statement. It is
// guarded on a held booking whose hold is live, whose payment mode is $2 and
// that has no paid or saved row of that kind yet. It reads the attempt (the
// rows of that kind so far) and the newest pending row whose session still has
// more than five minutes to run. When there is no such open session it also
// extends the hold and its cells to $3 and records the client's agreement
// (the policy tick, and for a card the fee). A client who has no open session
// cannot start another one after payMaxSessions sessions of the kind or when the
// hold began more than payMaxHold ago: otherwise repeating the request would keep
// a slot blocked, and open Stripe sessions, without ever paying. $1 the booking id, $2 the kind
// (the booking's payment mode), $3 the new end of the hold. A deposit is
// what is left after the booking's gift voucher part.
const startPaySQL = `WITH b AS (SELECT b.id, b.ref, b.hold_id, b.stripe_customer_id, b.currency,
     CASE WHEN b.payment_mode = 'deposit' THEN b.deposit_cents - LEAST(b.voucher_cents, b.deposit_cents) ELSE b.noshow_fee_cents END AS cents
   FROM sbk_bookings b JOIN sbk_holds h ON h.id = b.hold_id AND h.expires_at > now()
   WHERE b.id = $1::bigint AND b.status = 'held' AND b.payment_mode = $2::text
     AND NOT EXISTS (SELECT 1 FROM sbk_payments p WHERE p.booking_id = b.id AND p.kind = $2::text AND p.status IN ('paid', 'saved'))
     AND (EXISTS (SELECT 1 FROM sbk_payments p WHERE p.booking_id = b.id AND p.kind = $2::text AND p.status = 'pending'
         AND p.session_expires_at > now() + interval '5 minutes')
       OR ((SELECT count(*) FROM sbk_payments p WHERE p.booking_id = b.id AND p.kind = $2::text) < ` + payMaxSessions + `
         AND h.created_at > now() - interval '` + payMaxHold + `'))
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

// payRow is a payment row of ours, found by what a webhook event names. The
// event is trusted only through this row, never through its own metadata.
type payRow struct {
	ID        int64   `json:"id"`
	BookingID int64   `json:"booking_id"`
	Status    string  `json:"status"`
	Amount    int64   `json:"amount"`
	Currency  string  `json:"currency"`
	Customer  *string `json:"customer"`
	Booking   string  `json:"booking_status"`
}

const payRowSelect = `SELECT (SELECT jsonb_build_object('id', p.id, 'booking_id', p.booking_id, 'status', p.status,
   'amount', p.amount_cents, 'currency', p.currency, 'customer', b.stripe_customer_id, 'booking_status', b.status)
 FROM sbk_payments p JOIN sbk_bookings b ON b.id = p.booking_id WHERE `

// payRowBySession finds the row of a Checkout session of this kind whose
// booking carries this ref. nil when there is none.
func payRowBySession(session, kind, ref string) (*payRow, error) {
	var row *payRow
	err := dbJSON(payRowSelect+`p.stripe_session_id = $1::text AND p.kind = $2::text AND b.ref = $3::text LIMIT 1)`, &row, session, kind, ref)
	return row, err
}

// payRowByIntent finds the row of a payment intent of this kind. nil when none.
func payRowByIntent(intent, kind string) (*payRow, error) {
	var row *payRow
	err := dbJSON(payRowSelect+`p.stripe_intent_id = $1::text AND p.kind = $2::text ORDER BY p.id DESC LIMIT 1)`, &row, intent, kind)
	return row, err
}

// payRowByFeeRef finds the open fee row of a booking by its ref, for an intent
// event whose intent the row never stored (the charge call timed out). A pending
// row whose charge call may still be running is not a candidate. nil when none.
func payRowByFeeRef(ref string) (*payRow, error) {
	var row *payRow
	err := dbJSON(payRowSelect+`p.kind = 'fee' AND (p.status = 'unsettled' OR (p.status = 'pending' AND p.updated_at < now() - interval '`+feeInFlight+`'))
 AND p.stripe_intent_id IS NULL AND b.ref = $1::text
 ORDER BY p.id DESC LIMIT 1)`, &row, ref)
	return row, err
}

// markDepositPaidSQL marks a pending deposit row paid and records what the
// booking has paid, in one statement. A repeat finds no pending row.
const markDepositPaidSQL = `WITH p AS (UPDATE sbk_payments SET status = 'paid', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
   updated_at = now() WHERE id = $1::bigint AND status = 'pending' RETURNING booking_id, amount_cents)
 UPDATE sbk_bookings SET paid_cents = p.amount_cents, updated_at = now() FROM p WHERE sbk_bookings.id = p.booking_id`

func markDepositPaid(rowID int64, intent string) error {
	return dbExec(markDepositPaidSQL, rowID, intent)
}

// markDuplicateDepositSQL turns a pending deposit row into money to give back
// when the booking has another paid deposit already (the client paid in two
// open sessions). The booking is left as it is. $1 the row, $2 the intent.
const markDuplicateDepositSQL = `UPDATE sbk_payments SET status = 'refund_due', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
   updated_at = now()
 WHERE id = $1::bigint AND status = 'pending' AND EXISTS (SELECT 1 FROM sbk_payments o
   WHERE o.booking_id = sbk_payments.booking_id AND o.kind = 'deposit' AND o.status = 'paid' AND o.id <> sbk_payments.id)`

// markCardSavedSQL marks a pending card row saved and keeps the card (the pm_
// id) on the booking, in one statement.
const markCardSavedSQL = `WITH p AS (UPDATE sbk_payments SET status = 'saved', updated_at = now() WHERE id = $1::bigint AND status = 'pending'
   RETURNING booking_id)
 UPDATE sbk_bookings SET stripe_payment_method_id = $2::text, updated_at = now() FROM p WHERE sbk_bookings.id = p.booking_id`

func markCardSaved(rowID int64, pm string) error { return dbExec(markCardSavedSQL, rowID, pm) }

// refundDueSQL turns a paid or pending row into money to give back, and ends
// the held booking it belonged to (with its held test), frees its hold and
// queues the owner notice, in one statement. $1 the row, $2 the amount Stripe
// took when it differs from the row (0 = as stored), $3 its currency ("" = as
// stored), $4 the payment intent, $5 the owner's address ("" = none).
const refundDueSQL = `WITH p AS (UPDATE sbk_payments SET status = 'refund_due',
     amount_cents = CASE WHEN $2::bigint > 0 THEN $2::bigint ELSE amount_cents END,
     currency = CASE WHEN $3::text <> '' THEN $3::text ELSE currency END,
     stripe_intent_id = COALESCE(NULLIF($4::text, ''), stripe_intent_id), updated_at = now()
   WHERE id = $1::bigint AND status IN ('pending', 'paid') RETURNING booking_id),
 b AS (UPDATE sbk_bookings SET status = 'expired', updated_at = now() FROM p
   WHERE sbk_bookings.id = p.booking_id AND sbk_bookings.status = 'held' RETURNING sbk_bookings.id, sbk_bookings.hold_id),
 k AS (UPDATE sbk_bookings SET status = 'expired', updated_at = now() WHERE parent_booking_id IN (SELECT id FROM b) AND status = 'held' RETURNING id),
 h AS (UPDATE sbk_holds SET expires_at = now() WHERE id IN (SELECT hold_id FROM b) RETURNING 1),
 c AS (UPDATE sbk_cells SET expires_at = now() WHERE hold_id IN (SELECT hold_id FROM b) AND booking_id IS NULL RETURNING 1),
 m AS (INSERT INTO sbk_mail_queue (kind, ref, to_email) SELECT '` + mailOwner + `', p.booking_id::text || ':refunded', $5::text FROM p WHERE $5::text <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('due', (SELECT count(*) FROM p), 'expired', (SELECT count(*) FROM b))`

// markRefundDue gives the money of a row back: see refundDueSQL.
func markRefundDue(rowID, amount int64, currency, intent, contact string) error {
	var out struct{}
	return dbJSON(refundDueSQL, &out, rowID, amount, currency, intent, contact)
}

// markBookingLostSQL ends a held booking that could not be confirmed and took
// no money (a saved card whose time was taken), with its test and its hold.
const markBookingLostSQL = `WITH b AS (UPDATE sbk_bookings SET status = 'expired', updated_at = now() WHERE id = $1::bigint AND status = 'held'
   RETURNING id, hold_id),
 k AS (UPDATE sbk_bookings SET status = 'expired', updated_at = now() WHERE parent_booking_id IN (SELECT id FROM b) AND status = 'held' RETURNING id),
 h AS (UPDATE sbk_holds SET expires_at = now() WHERE id IN (SELECT hold_id FROM b) RETURNING 1),
 c AS (UPDATE sbk_cells SET expires_at = now() WHERE hold_id IN (SELECT hold_id FROM b) AND booking_id IS NULL RETURNING 1)
SELECT jsonb_build_object('expired', (SELECT count(*) FROM b))`

func markBookingLost(bookingID int64) error {
	var out struct{}
	return dbJSON(markBookingLostSQL, &out, bookingID)
}

// markFeePaidSQL marks a no-show fee row paid and queues the client's mail
// (once), in one statement. $1 the row, $2 the payment intent that was paid.
const markFeePaidSQL = `WITH p AS (UPDATE sbk_payments SET status = 'paid', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
     updated_at = now() WHERE id = $1::bigint AND kind = 'fee' AND status IN ('pending', 'requires_action', 'unsettled') RETURNING id, booking_id),
 m AS (INSERT INTO sbk_mail_queue (kind, ref, to_email)
   SELECT '` + mailNoShowFee + `', p.booking_id::text || ':' || p.id::text, cl.email
   FROM p JOIN sbk_bookings b ON b.id = p.booking_id JOIN sbk_clients cl ON cl.id = b.client_id WHERE cl.email <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('paid', (SELECT count(*) FROM p), 'mail', (SELECT count(*) FROM m))`

func markFeePaid(rowID int64, intent string) error {
	var out struct{}
	return dbJSON(markFeePaidSQL, &out, rowID, intent)
}

// markFeeFailedSQL ends a fee row whose charge failed. Only a pending (or
// unsettled) row: a
// row that waits for the client to authenticate (requires_action) is left to
// its link, since Stripe reports that wait as a failed payment as well.
const markFeeFailedSQL = `UPDATE sbk_payments SET status = 'failed', updated_at = now() WHERE id = $1::bigint AND kind = 'fee' AND status IN ('pending', 'unsettled')`

func markFeeFailed(rowID int64) error { return dbExec(markFeeFailedSQL, rowID) }

// releaseSessionSQL ends an expired Checkout session in the books. The
// booking becomes expired, and its hold and cells free at once, only when it is
// still held and has no other pending row with a session that is still open
// (a restart opens the new session before the old one's event arrives). A fee
// row only closes. $1 the session, $2 the kind, $3 the booking ref.
const releaseSessionSQL = `WITH p AS (UPDATE sbk_payments SET status = 'expired', updated_at = now()
   WHERE stripe_session_id = $1::text AND kind = $2::text AND status IN ('pending', 'requires_action')
     AND booking_id = (SELECT id FROM sbk_bookings WHERE ref = $3::text) RETURNING id, booking_id, kind),
 b AS (SELECT bk.id, bk.hold_id FROM p JOIN sbk_bookings bk ON bk.id = p.booking_id
   WHERE p.kind <> 'fee' AND bk.status = 'held'
     AND NOT EXISTS (SELECT 1 FROM sbk_payments o WHERE o.booking_id = bk.id AND o.status = 'pending' AND o.id <> p.id
       AND o.session_expires_at > now())
   FOR UPDATE OF bk),
 e AS (UPDATE sbk_bookings SET status = 'expired', updated_at = now() WHERE id IN (SELECT id FROM b) RETURNING id),
 k AS (UPDATE sbk_bookings SET status = 'expired', updated_at = now() WHERE parent_booking_id IN (SELECT id FROM b) AND status = 'held' RETURNING id),
 h AS (UPDATE sbk_holds SET expires_at = now() WHERE id IN (SELECT hold_id FROM b) RETURNING 1),
 c AS (UPDATE sbk_cells SET expires_at = now() WHERE hold_id IN (SELECT hold_id FROM b) AND booking_id IS NULL RETURNING 1)
SELECT jsonb_build_object('closed', (SELECT count(*) FROM p), 'expired', (SELECT count(*) FROM e))`

// releaseSession returns whether a row was closed and whether the booking was
// expired with it.
func releaseSession(session, kind, ref string) (closed, expired bool, err error) {
	var out struct {
		Closed  int64 `json:"closed"`
		Expired int64 `json:"expired"`
	}
	err = dbJSON(releaseSessionSQL, &out, session, kind, ref)
	return out.Closed > 0, out.Expired > 0, err
}

// markRefundedAmountSQL reconciles a charge.refunded event.
const markRefundedAmountSQL = `UPDATE sbk_payments SET refunded_cents = GREATEST(refunded_cents, $2::bigint),
   status = CASE WHEN GREATEST(refunded_cents, $2::bigint) >= amount_cents AND amount_cents > 0 THEN 'refunded' ELSE status END,
   updated_at = now()
 WHERE stripe_intent_id = $1::text AND kind IN ('deposit', 'fee', 'voucher') AND status IN ('paid', 'refund_due', 'refund_failed', 'refunded')`

// markRefundedAmount sets what Stripe says is refunded (never lower than what
// is known), and reports how many rows it touched.
func markRefundedAmount(intent string, refunded int64) (int64, error) {
	return dbExecN(markRefundedAmountSQL, intent, refunded)
}

// eventSeen reports whether a Stripe event was handled before.
func eventSeen(eventID string) (bool, error) {
	var seen bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM sbk_webhook_events WHERE event_id = $1::text))`, &seen, eventID)
	return seen, err
}

// recordEvent remembers a handled event, so a replay does nothing.
func recordEvent(eventID, typ string, bookingID int64, outcome string) error {
	var booking any
	if bookingID > 0 {
		booking = bookingID
	}
	return dbExec(`INSERT INTO sbk_webhook_events (event_id, type, booking_id, outcome) VALUES ($1::text, $2::text, $3::bigint, $4::text)
 ON CONFLICT (event_id) DO NOTHING`, eventID, typ, booking, outcome)
}
