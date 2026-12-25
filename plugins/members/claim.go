package main

import (
	"strings"
	"unicode/utf8"
)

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
	`cancel_at_period_end = c.cancel_at_period_end, plan_event_at = c.plan_event_at, invoice_event_at = c.invoice_event_at, past_due_since = c.past_due_since, collection = 'card', invoice_due_at = NULL, ` +
	`fulfilment = coalesce(c.fulfilment, members.fulfilment), delivery_address = CASE WHEN c.fulfilment IS NULL THEN members.delivery_address ELSE c.delivery_address END FROM c WHERE members.id = c.member_id RETURNING members.id) ` +
	`SELECT (SELECT count(*) FROM u)`

// sqlApplyClaimSubscription is sqlApplySubscription for a pending claim.
const sqlApplyClaimSubscription = `WITH m AS (SELECT id FROM pending_claims WHERE subscription_id = $1 ` +
	`OR (nullif($3::text, '') IS NOT NULL AND customer_id = nullif($2::text, '') AND (subscription_id IS NULL OR plan_status IN ('canceled', 'incomplete_expired')))), ` +
	`u AS (UPDATE pending_claims SET subscription_id = CASE WHEN plan_status IN ('canceled', 'incomplete_expired') THEN $1 ELSE coalesce(subscription_id, $1) END, ` +
	`customer_id = coalesce(customer_id, nullif($2::text, '')), ` +
	`tier_slug = coalesce((SELECT slug FROM tiers WHERE nullif($9::text, '') IN (monthly_price_id, quarterly_price_id, annual_price_id)), tier_slug, nullif($3::text, '')), ` +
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

// A claim is live unless its subscription ended: every status but these two.
// Pruning never deletes a live claim, because its subscription keeps billing.
const claimEnded = `plan_status IN ('canceled', 'incomplete_expired')`

// sqlPruneClaims drops claims nobody used within pendingTTL, when their
// subscription has ended.
const sqlPruneClaims = `DELETE FROM pending_claims WHERE id IN (SELECT id FROM pending_claims WHERE created_at < $1::timestamptz AND ` + claimEnded + ` LIMIT $2::int)`

// sqlStuckClaims counts the claims older than pendingTTL that prune keeps
// because their subscription is live.
const sqlStuckClaims = `SELECT count(*) FROM pending_claims WHERE created_at < $1::timestamptz AND NOT (` + claimEnded + `)`

// sqlMemberClaim answers the id of the member's newest live claim, or 0.
const sqlMemberClaim = `SELECT coalesce((SELECT id FROM pending_claims WHERE member_id = $1::bigint AND NOT (` + claimEnded + `) ` +
	`ORDER BY created_at DESC, id DESC LIMIT 1), 0)`

// sqlWaitingClaims answers the claims the owner may need to act on: how many,
// and the newest waitingClaimsShown of them.
const sqlWaitingClaims = `SELECT jsonb_build_object('total', (SELECT count(*) FROM pending_claims WHERE NOT (` + claimEnded + `)), ` +
	`'rows', coalesce((SELECT jsonb_agg(r ORDER BY r.sort_at DESC, r.id DESC) FROM (SELECT c.id, m.email, c.tier_slug, c.plan_status, ` +
	`to_char(c.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS created, coalesce(c.customer_id, '') AS customer_id, c.created_at AS sort_at ` +
	`FROM pending_claims c JOIN members m ON m.id = c.member_id WHERE NOT (c.` + claimEnded + `) ` +
	`ORDER BY c.created_at DESC, c.id DESC LIMIT 50) r), '[]'::jsonb))`

// waitingClaimsShown is the number of rows sqlWaitingClaims returns.
const waitingClaimsShown = 50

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
	if !rateAllow(m.Email) {
		logWarn("claim: mail not sent, address over its hourly limit")
		return nil
	}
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

// attachPending is attachClaim for any other email-verified sign-in: the
// member proved the mailbox, so their newest live claim moves to them, once,
// unless they hold a live subscription. Failures are logged and never stop the
// sign-in.
func attachPending(memberID int64) {
	var id int64
	if err := dbJSON(sqlMemberClaim, &id, memberID); err != nil {
		logWarn("signin: claim lookup " + hostCode(err))
		return
	}
	if id == 0 {
		return
	}
	var n int
	if err := dbJSON(sqlAttachClaim, &n, memberID, id); err != nil {
		logWarn("signin: claim " + hostCode(err))
		return
	}
	if n > 0 {
		logWarn("signin: pending payment attached")
	}
}

// waitingClaim is one row of sqlWaitingClaims.
type waitingClaim struct {
	ID         int64  `json:"id"`
	Email      string `json:"email"`
	Tier       string `json:"tier_slug"`
	Status     string `json:"plan_status"`
	Created    string `json:"created"`
	CustomerID string `json:"customer_id"`
}

// claimView is a waiting claim as the owner sees it: the address is masked.
type claimView struct {
	ID         int64  `json:"id"`
	Email      string `json:"email"`
	Tier       string `json:"tier"`
	Status     string `json:"status"`
	Created    string `json:"created"`
	CustomerID string `json:"customer_id"`
}

// waitingClaims is the answer of GET /admin/tiers about claims.
type waitingClaims struct {
	Total int         `json:"total"`
	Rows  []claimView `json:"rows"`
}

// maskEmail keeps the first character and the domain: a***@example.com.
func maskEmail(email string) string {
	i := strings.LastIndex(email, "@")
	if i < 1 {
		return "***"
	}
	r, _ := utf8.DecodeRuneInString(email)
	return string(r) + "***" + email[i:]
}

func listWaitingClaims() (waitingClaims, error) {
	var raw struct {
		Total int            `json:"total"`
		Rows  []waitingClaim `json:"rows"`
	}
	out := waitingClaims{Rows: []claimView{}}
	if err := dbJSON(sqlWaitingClaims, &raw); err != nil {
		return out, err
	}
	out.Total = raw.Total
	for _, c := range raw.Rows {
		out.Rows = append(out.Rows, claimView{ID: c.ID, Email: maskEmail(c.Email), Tier: c.Tier, Status: c.Status, Created: c.Created, CustomerID: c.CustomerID})
	}
	return out, nil
}
