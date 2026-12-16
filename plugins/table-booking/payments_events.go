package main

// feeInFlight is how long a pending fee row may still have its charge call
// running: past it the row is a candidate for an intent event that names the
// booking.
const feeInFlight = "30 seconds"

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
 FROM tb_payments p JOIN tb_bookings b ON b.id = p.booking_id WHERE `

// payRowBySession finds the row of a Checkout session of this kind whose
// booking is the one the session names. nil when there is none.
func payRowBySession(session, kind string, bookingID int64) (*payRow, error) {
	var row *payRow
	err := dbJSON(payRowSelect+`p.stripe_session_id = $1::text AND p.kind = $2::text AND p.booking_id = $3::bigint LIMIT 1)`, &row, session, kind, bookingID)
	return row, err
}

// payRowByIntent finds the row of a payment intent of this kind. nil when none.
func payRowByIntent(intent, kind string) (*payRow, error) {
	var row *payRow
	err := dbJSON(payRowSelect+`p.stripe_intent_id = $1::text AND p.kind = $2::text ORDER BY p.id DESC LIMIT 1)`, &row, intent, kind)
	return row, err
}

// payRowByFeeRef finds the open fee row of a booking, for an intent event whose
// intent the row never stored (the charge call timed out). A pending row whose
// charge call may still be running is not a candidate. nil when none.
func payRowByFeeRef(bookingID int64) (*payRow, error) {
	var row *payRow
	err := dbJSON(payRowSelect+`p.kind = 'fee' AND (p.status = 'unsettled' OR (p.status = 'pending' AND p.updated_at < now() - interval '`+feeInFlight+`'))
 AND p.stripe_intent_id IS NULL AND p.booking_id = $1::bigint
 ORDER BY p.id DESC LIMIT 1)`, &row, bookingID)
	return row, err
}

// feeInFlightFor reports whether a fee row of the booking is pending with no
// intent and its charge call may still be running (see feeInFlight).
func feeInFlightFor(bookingID int64) (bool, error) {
	var n int64
	err := dbJSON(`SELECT count(*) FROM tb_payments WHERE kind = 'fee' AND status = 'pending' AND stripe_intent_id IS NULL
 AND booking_id = $1::bigint AND updated_at >= now() - interval '`+feeInFlight+`'`, &n, bookingID)
	return n > 0, err
}

// markDepositPaidSQL marks a pending deposit or prepaid row paid and stores
// what Stripe took ($3, after a promotion code), in one statement. A repeat
// finds no pending row. $1 the row, $2 the intent.
const markDepositPaidSQL = `UPDATE tb_payments SET status = 'paid', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
   amount_cents = $3::bigint, updated_at = now() WHERE id = $1::bigint AND status = 'pending' AND kind IN ('deposit', 'prepaid')`

func markDepositPaid(rowID int64, intent string, total int64) error {
	return dbExec(markDepositPaidSQL, rowID, intent, total)
}

// markDuplicateDepositSQL turns a pending deposit row into money to give back
// when the booking has another paid one already (the guest paid in two open
// sessions). $1 the row, $2 the intent, $3 what Stripe took.
const markDuplicateDepositSQL = `UPDATE tb_payments SET status = 'refund_due', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
   amount_cents = $3::bigint, updated_at = now()
 WHERE id = $1::bigint AND status = 'pending' AND EXISTS (SELECT 1 FROM tb_payments o
   WHERE o.booking_id = tb_payments.booking_id AND o.kind IN ('deposit', 'prepaid') AND o.status = 'paid' AND o.id <> tb_payments.id)`

// markCardSavedSQL marks a pending guarantee row saved and keeps the card (the
// pm_ id) on the booking, in one statement. $1 the row, $2 the pm_ id, $3 the
// setup intent.
const markCardSavedSQL = `WITH p AS (UPDATE tb_payments SET status = 'saved', stripe_setup_intent_id = NULLIF($3::text, ''), updated_at = now()
   WHERE id = $1::bigint AND status = 'pending' AND kind = 'guarantee' RETURNING booking_id)
 UPDATE tb_bookings SET stripe_payment_method_id = $2::text, updated_at = now() FROM p WHERE tb_bookings.id = p.booking_id`

func markCardSaved(rowID int64, pm, setupIntent string) error {
	return dbExec(markCardSavedSQL, rowID, pm, setupIntent)
}

// markRefundDueSQL turns a pending or paid row into money to give back, in one
// statement. $1 the row, $2 the amount Stripe took when it differs from the row
// (0 = as stored), $3 its currency ("" = as stored), $4 the payment intent.
const markRefundDueSQL = `UPDATE tb_payments SET status = 'refund_due',
   amount_cents = CASE WHEN $2::bigint > 0 THEN $2::bigint ELSE amount_cents END,
   currency = CASE WHEN $3::text <> '' THEN $3::text ELSE currency END,
   stripe_intent_id = COALESCE(NULLIF($4::text, ''), stripe_intent_id), updated_at = now()
 WHERE id = $1::bigint AND status IN ('pending', 'paid') AND kind IN ('deposit', 'prepaid')`

// markRefundDue gives the money of a row back: see markRefundDueSQL.
func markRefundDue(rowID, amount int64, currency, intent string) error {
	return dbExec(markRefundDueSQL, rowID, amount, currency, intent)
}

// markBookingLostSQL ends a held booking that could not be confirmed, frees
// its hold (the release job gives the claims and counters back), turns a
// payment row into money to give back and queues the guest's `lost` mail, in
// ONE statement. $1 the booking, $2 the payment row (0 = none), $3 whether
// the booking took no money (a saved card): that mail is queued once per
// booking, a payment's with the row that turns into a refund.
const markBookingLostSQL = `WITH p AS (UPDATE tb_payments SET status = 'refund_due', updated_at = now()
   WHERE id = $2::bigint AND booking_id = $1::bigint AND status IN ('pending', 'paid') AND kind IN ('deposit', 'prepaid') RETURNING id),
 b AS (UPDATE tb_bookings SET status = 'expired', updated_at = now() WHERE id = $1::bigint AND status = 'held' RETURNING id, hold_id),
 h AS (UPDATE tb_holds SET expires_at = now() WHERE id IN (SELECT hold_id FROM b) RETURNING 1),
 m AS (INSERT INTO tb_mail_queue (kind, booking_id) SELECT '` + mailLost + `', $1::bigint
   WHERE EXISTS (SELECT 1 FROM p) OR ($3::bool AND NOT EXISTS (SELECT 1 FROM tb_mail_queue WHERE kind = '` + mailLost + `' AND booking_id = $1::bigint))
   RETURNING 1)
SELECT jsonb_build_object('due', (SELECT count(*) FROM p), 'expired', (SELECT count(*) FROM b), 'mail', (SELECT count(*) FROM m))`

// markBookingLost ends the booking of a payment (rowID > 0) or a saved card
// (rowID 0) whose table is gone: see markBookingLostSQL.
func markBookingLost(bookingID, rowID int64) error {
	var out struct{}
	return dbJSON(markBookingLostSQL, &out, bookingID, rowID, rowID == 0)
}

// markFeePaidSQL marks a no-show fee row paid. $1 the row, $2 the payment
// intent that was paid.
const markFeePaidSQL = `UPDATE tb_payments SET status = 'paid', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
   updated_at = now() WHERE id = $1::bigint AND kind = 'fee' AND status IN ('pending', 'requires_action', 'unsettled')`

func markFeePaid(rowID int64, intent string) error { return dbExec(markFeePaidSQL, rowID, intent) }

// markFeeFailedSQL ends a fee row whose charge failed. Only a pending (or
// unsettled) row: a row that waits for the guest to authenticate
// (requires_action) is left to its link, since Stripe reports that wait as a
// failed payment as well.
const markFeeFailedSQL = `UPDATE tb_payments SET status = 'failed', updated_at = now() WHERE id = $1::bigint AND kind = 'fee' AND status IN ('pending', 'unsettled')`

func markFeeFailed(rowID int64) error { return dbExec(markFeeFailedSQL, rowID) }

// markSessionExpiredSQL closes the row of an expired Checkout session. The
// booking's hold lapses by itself: nothing is freed here. $1 the row.
const markSessionExpiredSQL = `UPDATE tb_payments SET status = 'expired', updated_at = now()
 WHERE id = $1::bigint AND status IN ('pending', 'requires_action')`

func markSessionExpired(rowID int64) (bool, error) {
	n, err := dbExecN(markSessionExpiredSQL, rowID)
	return n > 0, err
}

// markRefundedAmountSQL reconciles a charge.refunded event: what Stripe says is
// refunded, never lower than what is known.
const markRefundedAmountSQL = `UPDATE tb_payments SET refunded_cents = GREATEST(refunded_cents, $2::bigint),
   status = CASE WHEN GREATEST(refunded_cents, $2::bigint) >= amount_cents AND amount_cents > 0 THEN 'refunded' ELSE status END,
   updated_at = now()
 WHERE stripe_intent_id = $1::text AND kind IN ('deposit', 'prepaid', 'fee', 'enquiry') AND status IN ('paid', 'refund_due', 'refund_failed', 'refunded')`

// markRefundedAmount reports how many rows it touched.
func markRefundedAmount(intent string, refunded int64) (int64, error) {
	return dbExecN(markRefundedAmountSQL, intent, refunded)
}

const eventSeenSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM tb_stripe_events WHERE event_id = $1::text))`

// eventSeen reports whether a Stripe event was handled before.
func eventSeen(eventID string) (bool, error) {
	var seen bool
	err := dbJSON(eventSeenSQL, &seen, eventID)
	return seen, err
}

const recordEventSQL = `INSERT INTO tb_stripe_events (event_id, type, booking_id, outcome) VALUES ($1::text, $2::text, $3::bigint, $4::text)
 ON CONFLICT (event_id) DO NOTHING`

// recordEvent remembers a handled event, so a replay does nothing.
func recordEvent(eventID, typ string, bookingID int64, outcome string) error {
	var booking any
	if bookingID > 0 {
		booking = bookingID
	}
	return dbExec(recordEventSQL, eventID, typ, booking, outcome)
}
