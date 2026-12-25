package main

import (
	"errors"
	"strconv"
	"time"
)

// A member's paid state lives in the plan columns of members (migration 002).
// It is written only from verified Stripe events and from the server-side read
// of a completed Checkout session, always as "set to", so a replay is a no-op.

var (
	// errRetry makes the webhook answer with an error so Stripe sends the event
	// again: it names a member who is not in the books yet.
	errRetry = errors.New("member not known yet")
	// errNoEmail is a Checkout session that names no usable address: it can
	// never be applied, so it is not retried.
	errNoEmail = errors.New("checkout session without a usable email")
	// errNotOurs is a subscription event without our tier that names no member
	// holding that subscription: another product's traffic, never recorded.
	errNotOurs = errors.New("subscription of another product")
)

// planState is what the books say about one member's plan.
type planState struct {
	Tier        string     `json:"tier"`
	Status      string     `json:"status"`
	Interval    string     `json:"interval"`
	PeriodEnd   *time.Time `json:"period_end"`
	CancelAtEnd bool       `json:"cancel_at_period_end"`
	CustomerID  string     `json:"customer_id"`
	CompTier    string     `json:"comp_tier"`
	CompUntil   *time.Time `json:"comp_until"`

	// PastDueSince is when the plan entered past_due; the grace counts from it.
	PastDueSince *time.Time `json:"past_due_since"`

	// Collection is "card" or "invoice" ("" before the first subscription).
	Collection string `json:"collection"`
	// InvoiceDueAt is the due date of the unpaid send_invoice invoice that
	// decides access (the epoch for a first invoice that grants nothing until
	// paid); nil when nothing is owed.
	InvoiceDueAt *time.Time `json:"invoice_due_at"`
}

const sqlPlanOf = `SELECT coalesce((SELECT jsonb_build_object('tier', coalesce(tier_slug, ''), 'status', coalesce(plan_status, ''), ` +
	`'interval', coalesce(plan_interval, ''), 'period_end', current_period_end, 'cancel_at_period_end', cancel_at_period_end, ` +
	`'customer_id', coalesce(stripe_customer_id, ''), 'comp_tier', coalesce(comp_tier, ''), 'comp_until', comp_until, 'past_due_since', past_due_since, ` +
	`'collection', coalesce(collection, ''), 'invoice_due_at', invoice_due_at) ` +
	`FROM members WHERE id = $1::bigint), '{}'::jsonb)`

// sqlSetCheckoutPlan keeps the status of a subscription a later event already
// described: it is set only for a member with no plan or another subscription.
const sqlSetCheckoutPlan = `UPDATE members SET stripe_customer_id = coalesce(nullif($2::text, ''), stripe_customer_id), ` +
	`plan_status = CASE WHEN plan_status IS NULL OR stripe_subscription_id IS DISTINCT FROM nullif($3::text, '') THEN $6::text ELSE plan_status END, ` +
	`cancel_at_period_end = CASE WHEN stripe_subscription_id IS DISTINCT FROM nullif($3::text, '') THEN false ELSE cancel_at_period_end END, ` +
	`past_due_since = CASE WHEN plan_status IS NULL OR stripe_subscription_id IS DISTINCT FROM nullif($3::text, '') THEN NULL ELSE past_due_since END, ` +
	`stripe_subscription_id = coalesce(nullif($3::text, ''), stripe_subscription_id), ` +
	`collection = 'card', invoice_due_at = NULL, ` +
	`tier_slug = $4::text, plan_interval = coalesce(nullif($5::text, ''), plan_interval) WHERE id = $1::bigint`

// The tier of a subscription event is, in this order: the tier whose current
// price is the event's price, the tier already stored, the Checkout metadata.
// The stored tier outranks the metadata because the metadata is never updated
// when a member changes plan in the portal, and an old price drops out of tiers
// when the owner reprices.

// sqlApplySubscription matches the member by subscription id, or by customer id
// while the member holds no subscription yet or only one that has ended (a
// returning customer's new subscription replaces it), and writes nothing from an event
// older than the last one applied. It answers how many members matched and
// changed, and whether the customer is a member at all.
const sqlApplySubscription = `WITH m AS (SELECT id FROM members WHERE stripe_subscription_id = $1 ` +
	`OR (nullif($3::text, '') IS NOT NULL AND stripe_customer_id = nullif($2::text, '') AND (stripe_subscription_id IS NULL OR plan_status IN ('canceled', 'incomplete_expired')))), ` +
	`u AS (UPDATE members SET stripe_subscription_id = CASE WHEN plan_status IN ('canceled', 'incomplete_expired') THEN $1 ELSE coalesce(stripe_subscription_id, $1) END, ` +
	`stripe_customer_id = coalesce(stripe_customer_id, nullif($2::text, '')), ` +
	`tier_slug = coalesce((SELECT slug FROM tiers WHERE nullif($9::text, '') IN (monthly_price_id, quarterly_price_id, annual_price_id)), tier_slug, nullif($3::text, '')), ` +
	`plan_status = $4::text, ` +
	`past_due_since = CASE WHEN $4::text = 'past_due' THEN coalesce(members. past_due_since, to_timestamp($8::bigint)) ELSE NULL END, ` +
	`plan_interval = coalesce(nullif($5::text, ''), plan_interval), ` +
	`current_period_end = coalesce(to_timestamp($6::bigint), current_period_end), ` +
	`cancel_at_period_end = coalesce($7::boolean, cancel_at_period_end), plan_event_at = to_timestamp($8::bigint), ` +
	`collection = coalesce(nullif($10::text, ''), collection), ` +
	`invoice_due_at = CASE WHEN $10::text = 'card' THEN NULL ELSE invoice_due_at END ` +
	`WHERE id IN (SELECT id FROM m) AND (plan_event_at IS NULL OR plan_event_at <= to_timestamp($8::bigint)) RETURNING id) ` +
	`SELECT jsonb_build_object('matched', (SELECT count(*) FROM m), 'updated', (SELECT count(*) FROM u), ` +
	`'known', EXISTS (SELECT 1 FROM members WHERE stripe_customer_id = nullif($2::text, '')))`

// sqlApplyInvoice only moves the period end forward, and never of a canceled
// plan. A paid invoice ends a past due state; a failed one starts it from an
// active or trialing plan. An invoice event older than the last subscription
// event applied changes nothing. Invoice events are ordered among themselves
// by their own time, invoice_event_at; plan_event_at stays the subscription
// events'.
const sqlApplyInvoice = `UPDATE members SET current_period_end = CASE WHEN $2::bigint IS NULL THEN current_period_end ` +
	`WHEN plan_status = 'canceled' THEN current_period_end ` +
	`ELSE greatest(coalesce(current_period_end, to_timestamp(0)), to_timestamp($2::bigint)) END, ` +
	`past_due_since = CASE WHEN $3::boolean THEN (CASE WHEN plan_status IN ('active', 'trialing') THEN to_timestamp($4::bigint) ` +
	`WHEN plan_status = 'past_due' THEN coalesce(past_due_since, to_timestamp($4::bigint)) ELSE past_due_since END) ` +
	`ELSE (CASE WHEN plan_status IN ('past_due', 'unpaid', 'incomplete') THEN NULL ELSE past_due_since END) END, ` +
	`plan_status = CASE WHEN $3::boolean THEN (CASE WHEN plan_status IN ('active', 'trialing') THEN 'past_due' ELSE plan_status END) ` +
	`ELSE (CASE WHEN plan_status IN ('past_due', 'unpaid', 'incomplete') THEN 'active' ELSE plan_status END) END, ` +
	`invoice_event_at = to_timestamp($4::bigint) ` +
	`WHERE stripe_subscription_id = $1 AND (plan_event_at IS NULL OR plan_event_at <= to_timestamp($4::bigint)) ` +
	`AND (invoice_event_at IS NULL OR invoice_event_at <= to_timestamp($4::bigint))`

// planOf reads the plan columns of a member. A member with none answers the
// zero planState.
func planOf(memberID int64) (planState, error) {
	var p planState
	err := dbJSON(sqlPlanOf, &p, memberID)
	return p, err
}

const sqlCheckoutOwner = `SELECT coalesce((SELECT true FROM members WHERE id = $1::bigint AND checkout_ref = $2::text), false)`

// checkoutMember finds or creates the member a Checkout belongs to, and says
// whether the checkout may act for them. The address on an anonymous Checkout
// is typed by the payer and nobody has verified it, so it is trusted only for
// a member this very session created. A member the payer was signed in as
// when they paid (client_reference_id, set by the server) is trusted too.
// Any other member who already has that address is left untouched.
func checkoutMember(p planPatch) (m *member, trusted bool, err error) {
	if id, err := strconv.ParseInt(p.MemberRef, 10, 64); err == nil && id > 0 {
		var rows []member
		if err := dbJSON(sqlMemberByID, &rows, id); err != nil {
			return nil, false, err
		}
		if len(rows) > 0 {
			return &rows[0], true, nil
		}
	}
	email, ok := normEmail(p.Email)
	if !ok {
		return nil, false, errNoEmail
	}
	ref := ""
	if p.SessionID != "" {
		ref = hashHex(p.SessionID)
	}
	if m, err = memberByEmail(email); err != nil {
		return nil, false, err
	}
	if m == nil {
		if m, err = insertPending(email, "checkout", true, ref); err != nil {
			return nil, false, err
		}
		if m != nil {
			return m, true, recordConsent(m.ID, "signup", consentTextVersion, "/subscribe", "checkout", true)
		}
		// lost a race with the other path to the same address
		if m, err = memberByEmail(email); err != nil || m == nil {
			return nil, false, errors.Join(err, errRetry)
		}
	}
	if ref == "" {
		return m, false, nil
	}
	err = dbJSON(sqlCheckoutOwner, &trusted, m.ID, ref)
	return m, trusted, err
}

// applyCheckoutCompleted records a completed subscription Checkout. For a
// trusted member it sets the customer, subscription and tier, and signIn is
// true. For an existing member reached only by an unverified address it
// writes nothing to the member and confirms nothing: the subscription is held
// as a pending claim and that member is mailed the claim link. The webhook and
// the return page both call it, in either order.
func applyCheckoutCompleted(p planPatch) (id int64, signIn bool, err error) {
	m, trusted, err := checkoutMember(p)
	if err != nil {
		return 0, false, err
	}
	if !trusted {
		return m.ID, false, holdClaim(m, p)
	}
	err = dbExec(sqlSetCheckoutPlan, m.ID, p.CustomerID, p.SubscriptionID, p.Tier, p.Interval, p.Status)
	return m.ID, err == nil, err
}

// applySubscription applies a subscription event. An event of ours that names
// no member yet is retried; one for a customer who has moved to another
// subscription, or one older than what is stored, changes nothing.
func applySubscription(p planPatch) error {
	var res struct {
		Matched, Updated int
		Known            bool
	}
	err := dbJSON(sqlApplySubscription, &res, p.SubscriptionID, p.CustomerID, p.Tier, p.Status, p.Interval, p.PeriodEnd, p.CancelAtEnd, p.EventAt, p.PriceID, p.Collection)
	if err != nil {
		return err
	}
	known := res.Known
	if res.Matched == 0 { // a subscription nobody has claimed yet
		var claim struct {
			Matched int
			Known   bool
		}
		err := dbJSON(sqlApplyClaimSubscription, &claim, p.SubscriptionID, p.CustomerID, p.Tier, p.Status, p.Interval, p.PeriodEnd, p.CancelAtEnd, p.EventAt, p.PriceID)
		if err != nil {
			return err
		}
		res.Matched, known = claim.Matched, known || claim.Known
	}
	if res.Matched == 0 && !p.Ours {
		return errNotOurs
	}
	if res.Matched == 0 && !known {
		return errRetry
	}
	return nil
}

// applyInvoice applies an invoice event to the member who holds the
// subscription, or to its pending claim; one for any other subscription
// changes nothing.
func applyInvoice(p planPatch) error {
	n, err := dbExecN(sqlApplyInvoice, p.SubscriptionID, p.PeriodEnd, p.PastDue, p.EventAt)
	if err != nil || n > 0 {
		return err
	}
	return dbExec(sqlApplyClaimInvoice, p.SubscriptionID, p.PeriodEnd, p.PastDue, p.EventAt)
}
