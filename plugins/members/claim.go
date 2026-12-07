package main

// A subscription paid at an anonymous Checkout by an address that already
// belongs to a member is not written to that member: the address was typed by
// the payer and nobody has shown they own the mailbox. It waits in
// pending_claims, away from the member row, and later Stripe events for it
// update that claim. The mail to the member's address holds a claim link; the
// member who opens it proves the mailbox, is signed in, and gets the
// subscription, unless they already hold a live one.

// heldNote is shown when a claim link signed the member in but their account
// already has a plan, so the claim stays pending (/welcome?claim=held).
const heldNote = "Your payment is on file. This account already has a plan, so nothing was changed."

// sqlHoldClaim stores the claim once per Checkout session, and not at all when
// a member already holds the subscription (a replay after the claim was used).
// It answers the new claim's id, or 0.
const sqlHoldClaim = `WITH i AS (INSERT INTO pending_claims (session_hash, member_id, customer_id, subscription_id, tier_slug, plan_status, plan_interval, created_at) ` +
	`SELECT $1::text, $2::bigint, nullif($3::text, ''), nullif($4::text, ''), $5::text, $6::text, nullif($7::text, ''), $8::timestamptz ` +
	`WHERE NOT EXISTS (SELECT 1 FROM members WHERE stripe_subscription_id = nullif($4::text, '')) ` +
	`ON CONFLICT (session_hash) DO NOTHING RETURNING id) SELECT coalesce((SELECT id FROM i), 0)`

// sqlAttachClaim moves a claim to its member, once, and only when the member
// holds no live subscription. It answers how many members it changed.
const sqlAttachClaim = `WITH c AS (DELETE FROM pending_claims WHERE id = $2::bigint AND member_id = $1::bigint ` +
	`AND NOT EXISTS (SELECT 1 FROM members WHERE id = $1::bigint AND plan_status IN ('trialing', 'active', 'past_due', 'unpaid')) RETURNING *), ` +
	`u AS (UPDATE members SET stripe_customer_id = coalesce(c.customer_id, members.stripe_customer_id), stripe_subscription_id = c.subscription_id, ` +
	`tier_slug = c.tier_slug, plan_status = c.plan_status, plan_interval = c.plan_interval, current_period_end = c.current_period_end, ` +
	`cancel_at_period_end = c.cancel_at_period_end, plan_event_at = c.plan_event_at, invoice_event_at = c.invoice_event_at, past_due_since = c.past_due_since FROM c WHERE members.id = c.member_id RETURNING members.id) ` +
	`SELECT (SELECT count(*) FROM u)`

// sqlApplyClaimSubscription is sqlApplySubscription for a pending claim.
const sqlApplyClaimSubscription = `WITH m AS (SELECT id FROM pending_claims WHERE subscription_id = $1 ` +
	`OR (customer_id = nullif($2::text, '') AND (subscription_id IS NULL OR plan_status IN ('canceled', 'incomplete_expired')))), ` +
	`u AS (UPDATE pending_claims SET subscription_id = CASE WHEN plan_status IN ('canceled', 'incomplete_expired') THEN $1 ELSE coalesce(subscription_id, $1) END, ` +
	`customer_id = coalesce(customer_id, nullif($2::text, '')), ` +
	`tier_slug = coalesce((SELECT slug FROM tiers WHERE nullif($9::text, '') IN (monthly_price_id, annual_price_id)), nullif($3::text, ''), tier_slug), ` +
	`plan_status = $4::text, ` +
	`past_due_since = CASE WHEN $4::text = 'past_due' THEN coalesce(pending_claims. past_due_since, to_timestamp($8::bigint)) ELSE NULL END, ` +
	`plan_interval = coalesce(nullif($5::text, ''), plan_interval), ` +
	`current_period_end = coalesce(to_timestamp($6::bigint), current_period_end), ` +
	`cancel_at_period_end = coalesce($7::boolean, cancel_at_period_end), plan_event_at = to_timestamp($8::bigint) ` +
	`WHERE id IN (SELECT id FROM m) AND (plan_event_at IS NULL OR plan_event_at <= to_timestamp($8::bigint)) RETURNING id) ` +
	`SELECT jsonb_build_object('matched', (SELECT count(*) FROM m), 'updated', (SELECT count(*) FROM u), ` +
	`'known', EXISTS (SELECT 1 FROM pending_claims WHERE customer_id = nullif($2::text, '')))`

// sqlApplyClaimInvoice is sqlApplyInvoice for a pending claim.
const sqlApplyClaimInvoice = `UPDATE pending_claims SET current_period_end = CASE WHEN $2::bigint IS NULL THEN current_period_end ` +
	`WHEN plan_status = 'canceled' THEN current_period_end ` +
	`ELSE greatest(coalesce(current_period_end, to_timestamp(0)), to_timestamp($2::bigint)) END, ` +
	`past_due_since = CASE WHEN $3::boolean THEN (CASE WHEN plan_status IN ('active', 'trialing') THEN to_timestamp($4::bigint) ` +
	`WHEN plan_status = 'past_due' THEN coalesce(past_due_since, to_timestamp($4::bigint)) ELSE past_due_since END) ` +
	`ELSE (CASE WHEN plan_status IN ('past_due', 'unpaid', 'incomplete') THEN NULL ELSE past_due_since END) END, ` +
	`plan_status = CASE WHEN $3::boolean THEN (CASE WHEN plan_status IN ('active', 'trialing') THEN 'past_due' ELSE plan_status END) ` +
	`ELSE (CASE WHEN plan_status IN ('past_due', 'unpaid', 'incomplete') THEN 'active' ELSE plan_status END) END, ` +
	`invoice_event_at = to_timestamp($4::bigint) ` +
	`WHERE subscription_id = $1 AND (plan_event_at IS NULL OR plan_event_at <= to_timestamp($4::bigint)) ` +
	`AND (invoice_event_at IS NULL OR invoice_event_at <= to_timestamp($4::bigint))`

// sqlPruneClaims drops claims nobody used within pendingTTL.
const sqlPruneClaims = `DELETE FROM pending_claims WHERE id IN (SELECT id FROM pending_claims WHERE created_at < $1::timestamptz LIMIT $2::int)`

// holdClaim stores the paid subscription of an anonymous Checkout as a pending
// claim of the member who owns the typed address, and mails that member the
// claim link. The webhook and the return page both get here; only the call
// that stores the claim mails. A mail that fails is logged: the claim stays.
func holdClaim(m *member, p planPatch) error {
	var id int64
	err := dbJSON(sqlHoldClaim, &id, hashHex(p.SessionID), m.ID, p.CustomerID, p.SubscriptionID, p.Tier, p.Status, p.Interval, timeArg(now()))
	if err != nil || id == 0 {
		return err
	}
	logWarn("checkout: payment held as a claim of an existing member")
	st, err := loadSettings()
	if err != nil {
		logWarn("claim: settings " + hostCode(err))
		return nil
	}
	raw, err := newClaimToken(m.ID, id)
	if err != nil {
		logWarn("claim: token " + hostCode(err))
		return nil
	}
	_ = sendLink(m.Email, "claim", raw, st)
	return nil
}

// attachClaim gives the member the pending subscription, unless they hold a
// live one: then the claim stays pending and the answer is false.
func attachClaim(memberID, claimID int64) (bool, error) {
	var n int
	if err := dbJSON(sqlAttachClaim, &n, memberID, claimID); err != nil {
		return false, err
	}
	if n == 0 {
		logWarn("claim: member already holds a plan or the claim is gone")
	}
	return n > 0, nil
}
