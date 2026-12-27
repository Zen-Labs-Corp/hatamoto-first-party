package main

import (
	"errors"
	"strings"
)

// errRetry asks Stripe to deliver the event again: it refers to something
// this plugin made (it carries our metadata) that is not stored yet, usually
// because the event arrived before the Checkout one.
var errRetry = errors.New("not known yet")

// invoicePaidSQL renews a membership from a paid invoice and records the
// payment. $1 subscription, $2 invoice id, $3 amount paid (minor units),
// $4 currency (upper case), $5 period end (unix seconds, 0 = unknown). The
// period end is the invoice's own, never incremented, and only moves forward;
// a cancelled membership stays cancelled, a past due one is active again.
// One purchase per invoice: the first invoice already belongs to the
// Checkout's purchase, and a replay finds its own row.
const invoicePaidSQL = `WITH m AS (SELECT id, customer_id, product_id FROM cb_memberships WHERE stripe_subscription_id = $1::text),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at, stripe_invoice_id, membership_id)
        SELECT m.customer_id, m.product_id, $3::int, $4::text, 'stripe', 'paid', now(), $2::text, m.id FROM m
        ON CONFLICT (stripe_invoice_id) DO NOTHING RETURNING id),
 u AS (UPDATE cb_memberships x SET current_period_end = greatest(COALESCE(x.current_period_end, to_timestamp(0)), to_timestamp($5::bigint)),
        status = CASE WHEN x.status = 'cancelled' THEN x.status ELSE 'active' END, updated_at = now()
       WHERE x.id = (SELECT id FROM m) RETURNING x.id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM m), 'inserted', EXISTS (SELECT 1 FROM p))`

// invoiceFailedSQL marks an active membership past due ($1 subscription, $2
// invoice) and queues one membership_failed email for it. A failure that
// arrives after its invoice was paid (Stripe does not order deliveries; a
// retry succeeded) changes nothing.
const invoiceFailedSQL = `WITH m AS (SELECT id FROM cb_memberships WHERE stripe_subscription_id = $1::text),
 u AS (UPDATE cb_memberships x SET status = 'past_due', updated_at = now()
        WHERE x.id = (SELECT id FROM m) AND x.status = 'active'
          AND NOT EXISTS (SELECT 1 FROM cb_purchases ip WHERE ip.stripe_invoice_id = $2::text AND ip.status = 'paid') RETURNING x.id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'membership_failed', id FROM u
        ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM m), 'changed', EXISTS (SELECT 1 FROM u))`

// subscriptionSQL syncs a membership from a subscription event, newest event
// wins. $1 subscription, $2 membership status, $3 period end (0 = unknown),
// $4 cancel at period end, $5 event time, $6 ended at (0 = none), $7 deleted.
// A deleted subscription ends at the earlier of its period end and ended_at.
const subscriptionSQL = `WITH m AS (SELECT id FROM cb_memberships WHERE stripe_subscription_id = $1::text),
 u AS (UPDATE cb_memberships x SET status = $2::text, cancel_at_period_end = $4::boolean, stripe_event_at = to_timestamp($5::bigint), updated_at = now(),
        current_period_end = CASE
          WHEN $7::boolean AND $6::bigint > 0 THEN least(COALESCE(CASE WHEN $3::bigint > 0 THEN to_timestamp($3::bigint) END, x.current_period_end, to_timestamp($6::bigint)), to_timestamp($6::bigint))
          WHEN $3::bigint > 0 THEN to_timestamp($3::bigint)
          ELSE x.current_period_end END
       WHERE x.id = (SELECT id FROM m) AND (x.stripe_event_at IS NULL OR x.stripe_event_at <= to_timestamp($5::bigint)) RETURNING x.id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM m), 'applied', EXISTS (SELECT 1 FROM u))`

// applyInvoicePaid renews the membership of a paid invoice and grants the
// plan's units for the period once per invoice (grantPlan). The outcome is
// "renewed", "known" (a replay) or "ignored" (not ours); an invoice of ours
// whose membership is not stored yet is errRetry.
func applyInvoicePaid(in invoiceInfo, created int64) (string, error) {
	if in.Subscription == "" {
		return "ignored", nil
	}
	var out struct {
		Found    bool `json:"found"`
		Inserted bool `json:"inserted"`
	}
	if err := dbJSON(invoicePaidSQL, &out, in.Subscription, in.ID, in.AmountPaid, strings.ToUpper(in.Currency), in.PeriodEnd); err != nil {
		return "", err
	}
	switch {
	case !out.Found && in.Meta.ours():
		return "", errRetry
	case !out.Found:
		return "ignored", nil
	}
	if err := grantPlan(in); err != nil {
		return "", err
	}
	if out.Inserted {
		return "renewed", nil
	}
	return "known", nil
}

// applyInvoiceFailed marks the membership past due.
func applyInvoiceFailed(in invoiceInfo) (string, error) {
	if in.Subscription == "" {
		return "ignored", nil
	}
	var out struct {
		Found   bool `json:"found"`
		Changed bool `json:"changed"`
	}
	if err := dbJSON(invoiceFailedSQL, &out, in.Subscription, in.ID); err != nil {
		return "", err
	}
	switch {
	case !out.Found && in.Meta.ours():
		return "", errRetry
	case !out.Found:
		return "ignored", nil
	case out.Changed:
		return "past_due", nil
	}
	return "known", nil
}

// applySubscription syncs a subscription event. A state the plugin does not
// map is ignored.
func applySubscription(in subscriptionInfo, created int64, deleted bool) (string, error) {
	status, apply := membershipStatus(in.Status)
	if deleted {
		status, apply = "cancelled", true
	}
	if !apply {
		return "ignored", nil
	}
	var out struct {
		Found   bool `json:"found"`
		Applied bool `json:"applied"`
	}
	if err := dbJSON(subscriptionSQL, &out, in.ID, status, in.PeriodEnd, in.CancelAtPeriodEnd, created, in.EndedAt, deleted); err != nil {
		return "", err
	}
	switch {
	case !out.Found && in.Meta.ours():
		return "", errRetry
	case !out.Found:
		return "ignored", nil
	case out.Applied:
		return "applied", nil
	}
	return "stale", nil
}
