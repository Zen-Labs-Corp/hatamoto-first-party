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
}

const sqlPlanOf = `SELECT coalesce((SELECT jsonb_build_object('tier', coalesce(tier_slug, ''), 'status', coalesce(plan_status, ''), ` +
	`'interval', coalesce(plan_interval, ''), 'period_end', current_period_end, 'cancel_at_period_end', cancel_at_period_end, ` +
	`'customer_id', coalesce(stripe_customer_id, ''), 'comp_tier', coalesce(comp_tier, ''), 'comp_until', comp_until) ` +
	`FROM members WHERE id = $1::bigint), '{}'::jsonb)`

// sqlSetCheckoutPlan keeps the status of a subscription a later event already
// described: it is set only for a member with no plan or another subscription.
const sqlSetCheckoutPlan = `UPDATE members SET stripe_customer_id = coalesce(nullif($2::text, ''), stripe_customer_id), ` +
	`plan_status = CASE WHEN plan_status IS NULL OR stripe_subscription_id IS DISTINCT FROM nullif($3::text, '') THEN $6::text ELSE plan_status END, ` +
	`cancel_at_period_end = CASE WHEN stripe_subscription_id IS DISTINCT FROM nullif($3::text, '') THEN false ELSE cancel_at_period_end END, ` +
	`stripe_subscription_id = coalesce(nullif($3::text, ''), stripe_subscription_id), ` +
	`tier_slug = $4::text, plan_interval = coalesce(nullif($5::text, ''), plan_interval) WHERE id = $1::bigint`

// sqlApplySubscription matches the member by subscription id, or by customer id
// while the member holds no subscription yet, and writes nothing from an event
// older than the last one applied. It answers how many members matched and
// changed, and whether the customer is a member at all.
const sqlApplySubscription = `WITH m AS (SELECT id FROM members WHERE stripe_subscription_id = $1 ` +
	`OR (stripe_subscription_id IS NULL AND stripe_customer_id = nullif($2::text, ''))), ` +
	`u AS (UPDATE members SET stripe_subscription_id = coalesce(stripe_subscription_id, $1), ` +
	`stripe_customer_id = coalesce(stripe_customer_id, nullif($2::text, '')), ` +
	`tier_slug = coalesce(nullif($3::text, ''), tier_slug), plan_status = $4::text, ` +
	`plan_interval = coalesce(nullif($5::text, ''), plan_interval), ` +
	`current_period_end = coalesce(to_timestamp($6::bigint), current_period_end), ` +
	`cancel_at_period_end = coalesce($7::boolean, cancel_at_period_end), plan_event_at = to_timestamp($8::bigint) ` +
	`WHERE id IN (SELECT id FROM m) AND (plan_event_at IS NULL OR plan_event_at <= to_timestamp($8::bigint)) RETURNING id) ` +
	`SELECT jsonb_build_object('matched', (SELECT count(*) FROM m), 'updated', (SELECT count(*) FROM u), ` +
	`'known', EXISTS (SELECT 1 FROM members WHERE stripe_customer_id = nullif($2::text, '')))`

// sqlApplyInvoice only moves the period end forward. A paid invoice ends a
// past due state; a failed one starts it from an active or trialing plan.
const sqlApplyInvoice = `UPDATE members SET current_period_end = CASE WHEN $2::bigint IS NULL THEN current_period_end ` +
	`ELSE greatest(coalesce(current_period_end, to_timestamp(0)), to_timestamp($2::bigint)) END, ` +
	`plan_status = CASE WHEN $3::boolean THEN (CASE WHEN plan_status IN ('active', 'trialing') THEN 'past_due' ELSE plan_status END) ` +
	`ELSE (CASE WHEN plan_status IN ('past_due', 'unpaid', 'incomplete') THEN 'active' ELSE plan_status END) END ` +
	`WHERE stripe_subscription_id = $1`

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
// writes nothing, confirms nothing, and mails that member their sign-in
// link. The webhook and the return page both call it, in either order.
func applyCheckoutCompleted(p planPatch) (id int64, signIn bool, err error) {
	m, trusted, err := checkoutMember(p)
	if err != nil {
		return 0, false, err
	}
	if !trusted {
		logWarn("checkout: email belongs to another member")
		if st, err := loadSettings(); err == nil {
			mailExisting(m, "", st)
		}
		return m.ID, false, nil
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
	err := dbJSON(sqlApplySubscription, &res, p.SubscriptionID, p.CustomerID, p.Tier, p.Status, p.Interval, p.PeriodEnd, p.CancelAtEnd, p.EventAt)
	if err != nil {
		return err
	}
	if res.Matched == 0 && p.Ours && !res.Known {
		return errRetry
	}
	return nil
}

// applyInvoice applies an invoice event; one for a subscription that is not a
// member's changes nothing.
func applyInvoice(p planPatch) error {
	_, err := dbExecN(sqlApplyInvoice, p.SubscriptionID, p.PeriodEnd, p.PastDue)
	return err
}
