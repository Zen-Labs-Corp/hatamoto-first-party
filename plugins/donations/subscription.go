package main

import (
	"errors"
	"time"
)

// errConflict means the compare-and-set kept losing; Stripe sends the event again.
var errConflict = errors.New("subscription update conflict")

// The store of recurring gifts: one subscriptions row per Stripe subscription,
// one gifts row per paid instalment. The decision is made in Go (mergeSub);
// the write is a compare-and-set on rev, so concurrent deliveries never lose
// an update.

const (
	// ensureSubSQL creates the subscription row from the origin gift once.
	ensureSubSQL = `INSERT INTO subscriptions (gift_id, donor_id, stripe_subscription_id, frequency, amount_minor, currency)
SELECT id, donor_id, $2::text, frequency, amount_minor, currency FROM gifts WHERE id = $1::bigint AND frequency <> 'one_off'
ON CONFLICT DO NOTHING`

	subStateSQL = `SELECT jsonb_build_object('id', id, 'rev', rev, 'gift_id', gift_id, 'donor_id', COALESCE(donor_id, 0), 'status', status,
 'status_at', COALESCE(extract(epoch FROM status_at)::bigint, 0), 'customer', COALESCE(stripe_customer_id, ''),
 'period_end', COALESCE(extract(epoch FROM current_period_end)::bigint, 0), 'cancel_at_end', cancel_at_period_end,
 'failed_at', COALESCE(extract(epoch FROM failed_at)::bigint, 0), 'cancelled_at', COALESCE(extract(epoch FROM cancelled_at)::bigint, 0),
 'started_at', COALESCE(extract(epoch FROM started_at)::bigint, 0))
FROM subscriptions WHERE stripe_subscription_id = $1::text`

	casSubSQL = `UPDATE subscriptions SET status = $3::text, status_at = CASE WHEN $4::bigint > 0 THEN to_timestamp($4::bigint) END,
 stripe_customer_id = NULLIF($5::text, ''), current_period_end = CASE WHEN $6::bigint > 0 THEN to_timestamp($6::bigint) END,
 cancel_at_period_end = $7::boolean, failed_at = CASE WHEN $8::bigint > 0 THEN to_timestamp($8::bigint) END,
 cancelled_at = CASE WHEN $9::bigint > 0 THEN to_timestamp($9::bigint) END,
 started_at = CASE WHEN $10::bigint > 0 THEN to_timestamp($10::bigint) END, rev = rev + 1
WHERE id = $1::bigint AND rev = $2::bigint`

	linkOriginSQL    = `UPDATE gifts SET subscription_id = $2::bigint WHERE id = $1::bigint AND subscription_id IS NULL`
	donorCustomerSQL = `UPDATE donors SET stripe_customer_id = $2::text WHERE id = $1::bigint AND stripe_customer_id IS NULL`

	// fillFirstInstalmentSQL: the first invoice fills the origin gift, pending
	// or expired. It answers the gift as the receipt needs it.
	fillFirstInstalmentSQL = `WITH g AS (UPDATE gifts SET status = 'paid', paid_at = to_timestamp($4::bigint), invoice_id = $2::text,
 payment_intent = NULLIF($3::text, ''), amount_minor = $5::bigint, currency = upper($6::text), subscription_id = $7::bigint
WHERE id = $1::bigint AND status IN ('pending', 'expired') AND invoice_id IS NULL
RETURNING id, donor_id, marketing_consent, first_name, last_name, tribute_name, designation_label, currency, amount_minor, paid_at, frequency),
d AS (UPDATE donors SET last_gift_at = now(), marketing_consent = donors.marketing_consent OR g.marketing_consent,
 consent_at = CASE WHEN g.marketing_consent THEN COALESCE(donors.consent_at, now()) ELSE donors.consent_at END
 FROM g WHERE donors.id = g.donor_id)
SELECT jsonb_build_object('id', g.id, 'first_name', g.first_name, 'last_name', g.last_name,
 'email', COALESCE((SELECT email FROM donors WHERE donors.id = g.donor_id), ''),
 'tribute', g.tribute_name, 'label', g.designation_label, 'currency', g.currency,
 'amount_minor', g.amount_minor, 'paid_at', g.paid_at, 'frequency', g.frequency) FROM g`

	// insertInstalmentSQL: every later invoice is a new paid gift copied from
	// the origin. The unique invoice id makes a repeat a no-op.
	insertInstalmentSQL = `WITH g AS (INSERT INTO gifts (donor_id, first_name, last_name, tribute_name, amount_minor, currency, marketing_consent,
  frequency, designation_kind, designation_ref, designation_label, status, paid_at, invoice_id, payment_intent, subscription_id)
SELECT o.donor_id, o.first_name, o.last_name, o.tribute_name, $5::bigint, upper($6::text), false,
  o.frequency, o.designation_kind, o.designation_ref, o.designation_label, 'paid', to_timestamp($4::bigint), $2::text, NULLIF($3::text, ''), $7::bigint
FROM gifts o WHERE o.id = $1::bigint
ON CONFLICT (invoice_id) DO NOTHING
RETURNING id, donor_id, first_name, last_name, tribute_name, designation_label, currency, amount_minor, paid_at, frequency),
d AS (UPDATE donors SET last_gift_at = now() FROM g WHERE donors.id = g.donor_id)
SELECT jsonb_build_object('id', g.id, 'first_name', g.first_name, 'last_name', g.last_name,
 'email', COALESCE((SELECT email FROM donors WHERE donors.id = g.donor_id), ''),
 'tribute', g.tribute_name, 'label', g.designation_label, 'currency', g.currency,
 'amount_minor', g.amount_minor, 'paid_at', g.paid_at, 'frequency', g.frequency) FROM g`
)

// subRow is the stored subscription as subStateSQL answers it.
type subRow struct {
	ID      int64 `json:"id"`
	Rev     int64 `json:"rev"`
	GiftID  int64 `json:"gift_id"`
	DonorID int64 `json:"donor_id"`
	subState
}

// casTries is how often a lost compare-and-set is read and merged again.
const casTries = 3

// applyRecurring stores what one event says about a subscription and returns
// the outcome word and the origin gift id. A conflict that outlasts casTries
// is an error, so the webhook answers 503 and Stripe sends the event again.
func applyRecurring(s settings, p subPatch) (string, int64, error) {
	if p.GiftID > 0 && !giftTagOK(s.StripeHook, p.GiftID, p.GiftTag) {
		p.GiftID = 0 // not a gift of this site: its subscription is none of ours
	}
	if p.GiftID > 0 {
		if err := dbExec(ensureSubSQL, p.GiftID, p.SubID); err != nil {
			return "", 0, err
		}
	}
	var row subRow
	for try := 0; ; try++ {
		if err := dbJSON(subStateSQL, &row, p.SubID); err == errNoRows {
			return "ignored", 0, nil // another product on the same Stripe account
		} else if err != nil {
			return "", 0, err
		}
		next := mergeSub(row.subState, p)
		if next == row.subState {
			break
		}
		n, err := dbExecN(casSubSQL, row.ID, row.Rev, next.Status, next.StatusAt, next.Customer, next.PeriodEnd,
			next.CancelAtEnd, next.FailedAt, next.CancelledAt, next.StartedAt)
		if err != nil {
			return "", 0, err
		}
		if n == 1 {
			row.subState = next
			break
		}
		if try == casTries-1 {
			return "", 0, errConflict
		}
	}

	if err := dbExec(linkOriginSQL, row.GiftID, row.ID); err != nil {
		return "", 0, err
	}
	if row.Customer != "" && row.DonorID > 0 {
		if err := dbExec(donorCustomerSQL, row.DonorID, row.Customer); err != nil {
			return "", 0, err
		}
	}

	if p.Inv == nil {
		switch {
		case row.Status == "cancelled":
			// The Gift Aid declaration made with this gift stops at the
			// cancellation date. Upkeep runs the same statement, so a failure
			// here only waits for it.
			if err := dbExec(giftAidEndCancelledSQL); err != nil {
				logWarn("giftaid end " + hostCode(err))
			}
			return "cancelled", row.GiftID, nil
		case p.Failed:
			return "past_due", row.GiftID, nil
		}
		return "subscription", row.GiftID, nil
	}
	return applyInstalment(s, row, *p.Inv)
}

// applyInstalment records one paid invoice and sends its receipt and notice.
func applyInstalment(s settings, row subRow, in instalment) (string, int64, error) {
	sql := insertInstalmentSQL
	if in.Reason == "subscription_create" {
		sql = fillFirstInstalmentSQL
	}
	if in.PaymentIntent == "" { // newer API versions have no payment_intent on the invoice
		pi, err := stripeInvoicePaymentIntent(s, in.InvoiceID)
		if errors.Is(err, errProviderDown) {
			return "", 0, err // Stripe sends the event again; a refund needs the payment intent
		}
		if err != nil {
			logWarn("invoice payment lookup failed")
		}
		in.PaymentIntent = pi
	}
	var g giftJSON
	err := dbJSON(sql, &g, row.GiftID, in.InvoiceID, in.PaymentIntent, in.PaidAt, in.AmountMinor, in.Currency, row.ID)
	if err == errNoRows {
		return "noop", row.GiftID, nil // this invoice is already recorded
	}
	if err != nil {
		return "", 0, err
	}
	if g.PaidAt.IsZero() {
		g.PaidAt = time.Unix(in.PaidAt, 0).UTC()
	}
	v := g.view()
	if err := sendReceipt(s, v); err != nil {
		logMailStep("receipt", err)
		_ = dbExec(receiptFailedSQL, g.ID)
	} else {
		_ = dbExec(receiptSentSQL, g.ID)
	}
	if err := sendNotice(s, v); err != nil {
		logMailStep("notice", err)
	}
	return "instalment", row.GiftID, nil
}
