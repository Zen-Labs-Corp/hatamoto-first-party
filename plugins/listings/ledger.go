package main

import (
	"errors"
	"time"
)

// The credit ledger (jobs contract section 6): lst_credits holds one row per
// movement. A grant is a positive delta with remaining credits, a spend is a
// negative delta, a give-back or a removal says so in reason. Every statement
// here is one writable CTE, so a credit moves at most once whatever the
// callers race on. The clock is bound by the caller, never read in SQL.

const (
	ledgerMonths    = 12     // credits expire this many months after they are granted
	ledgerRefPrefix = "lcr-" // client_reference_id of a credits Checkout session
)

var errNoLedgerCredit = errors.New("no credit")

// ledgerGrantSQL turns the open (or expired, paid late) purchase $1 of
// session $2 into a grant: remaining = delta, expiry from the payment, and
// the optional add-on as one extra feature credit. $3 payment intent (empty
// for a free order), $4 paid amount, $5 the clock, $6 months. The status
// guard and lst_credits_once_idx make a second event grant nothing.
const ledgerGrantSQL = `WITH g AS (UPDATE lst_credits SET status = 'paid', remaining = delta, paid_at = $5::timestamptz,
   expires_at = $5::timestamptz + make_interval(months => $6::int), payment_intent = $3::text, paid_minor = $4::bigint, updated_at = $5::timestamptz
  WHERE id = $1::bigint AND session_id = $2::text AND reason = 'purchase' AND status IN ('open', 'expired') RETURNING *),
 a AS (INSERT INTO lst_credits (contributor_id, delta, reason, kind, plan_id, grant_id, remaining, days, featured_days, status, expires_at, created_at, updated_at)
   SELECT g.contributor_id, 1, 'addon', 'feature', g.addon_plan_id, g.id, 1, 0, p.featured_days, 'done', g.expires_at, $5::timestamptz, $5::timestamptz
   FROM g JOIN lst_credit_plans p ON p.id = g.addon_plan_id
   ON CONFLICT DO NOTHING RETURNING id)
 SELECT coalesce((SELECT jsonb_build_object('contributor', g.contributor_id, 'n', g.delta + (SELECT count(*) FROM a)) FROM g), 'null'::jsonb)`

// ledgerGranted is what a grant gave: the buyer and how many credits.
type ledgerGranted struct {
	Contributor *int64 `json:"contributor"`
	N           int    `json:"n"`
}

// ledgerGrant grants purchase purchaseID once. A nil result means nothing was
// granted: already paid, no such open purchase or another session id.
func ledgerGrant(purchaseID int64, sessionID, intent string, paid int64, at time.Time) (*ledgerGranted, error) {
	var got *ledgerGranted
	if err := dbJSON(ledgerGrantSQL, &got, purchaseID, sessionID, intent, paid, stamp(at), ledgerMonths); err != nil {
		return nil, err
	}
	return got, nil
}

// ledgerSpendSQL takes one credit of kind $2 from the contributor's soonest
// expiring grant and records the spend. $3 reason, $4 entity, $5 pending id
// (nullable), $6 the clock. Two spenders of one last credit both pick the
// same grant; the loser re-checks remaining > 0 after the winner's commit and
// updates nothing, so its answer is null.
const ledgerSpendSQL = `WITH c AS (UPDATE lst_credits SET remaining = remaining - 1, updated_at = $6::timestamptz
  WHERE id = (SELECT id FROM lst_credits WHERE contributor_id = $1::bigint AND kind = $2::text AND remaining > 0 AND expires_at > $6::timestamptz
      ORDER BY expires_at, id LIMIT 1) AND remaining > 0
  RETURNING id, plan_id, days, featured_days),
 sp AS (INSERT INTO lst_credits (contributor_id, delta, reason, kind, plan_id, grant_id, entity_id, pending_id, days, featured_days, status, created_at, updated_at)
   SELECT $1::bigint, -1, $3::text, $2::text, plan_id, id, $4::text, $5::bigint, days, featured_days, 'done', $6::timestamptz, $6::timestamptz FROM c
   RETURNING id, grant_id, days, featured_days)
 SELECT coalesce((SELECT jsonb_build_object('id', id, 'grant_id', grant_id, 'days', days, 'featured_days', featured_days) FROM sp), 'null'::jsonb)`

// ledgerSpendRow is the spend a ledgerSpend wrote: its id, the grant it drew
// from and the days the grant's plan snapshot carries.
type ledgerSpendRow struct {
	ID           int64 `json:"id"`
	GrantID      int64 `json:"grant_id"`
	Days         int   `json:"days"`
	FeaturedDays int   `json:"featured_days"`
}

// ledgerSpend spends one credit for reason entry, renew or feature (the last
// takes a feature credit, the others an entry credit). pendingID is the draft
// of a new post, nil for the rest. errNoLedgerCredit means none is left.
func ledgerSpend(contributorID int64, reason, entityID string, pendingID *int64, at time.Time) (ledgerSpendRow, error) {
	kind := "entry"
	switch reason {
	case "entry", "renew":
	case "feature":
		kind = "feature"
	default:
		return ledgerSpendRow{}, errors.New("unknown spend reason")
	}
	var pending any
	if pendingID != nil {
		pending = *pendingID
	}
	// A second try covers two spenders that picked the same grant while
	// another one still has credits: the loser re-reads.
	for try := 0; try < 2; try++ {
		var got *ledgerSpendRow
		if err := dbJSON(ledgerSpendSQL, &got, contributorID, kind, reason, entityID, pending, stamp(at)); err != nil {
			return ledgerSpendRow{}, err
		}
		if got != nil {
			return *got, nil
		}
	}
	return ledgerSpendRow{}, errNoLedgerCredit
}

// ledgerReturnSQL gives the credit of spend $1 back as a new grant that keeps
// the expiry of the grant it came from. lst_credits_once_idx lets a spend be
// returned once. $2 is the clock.
const ledgerReturnSQL = `WITH ins AS (INSERT INTO lst_credits (contributor_id, delta, reason, kind, plan_id, grant_id, remaining, days, featured_days, status, expires_at, created_at, updated_at)
  SELECT s.contributor_id, 1, 'returned', s.kind, s.plan_id, s.id, 1, s.days, s.featured_days, 'done', g.expires_at, $2::timestamptz, $2::timestamptz
  FROM lst_credits s JOIN lst_credits g ON g.id = s.grant_id
  WHERE s.id = $1::bigint AND s.delta < 0 AND s.reason IN ('entry', 'renew', 'feature') AND s.contributor_id IS NOT NULL
  ON CONFLICT DO NOTHING RETURNING id)
 SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM ins))`

// ledgerReturn gives back the credit of spend spendID; false when it was
// already given back (or the spend or its grant is gone).
func ledgerReturn(spendID int64, at time.Time) (bool, error) {
	var out struct {
		OK bool `json:"ok"`
	}
	if err := dbJSON(ledgerReturnSQL, &out, spendID, stamp(at)); err != nil {
		return false, err
	}
	return out.OK, nil
}

// ledgerRemoveSQL sets the contributor's remaining credits to 0 and writes
// one negative 'removed' row per grant it emptied. Spent credits stay spent.
// $1 contributor, $2 the clock.
const ledgerRemoveSQL = `WITH o AS (SELECT id, remaining FROM lst_credits WHERE contributor_id = $1::bigint AND remaining > 0 FOR UPDATE),
 u AS (UPDATE lst_credits c SET remaining = 0, updated_at = $2::timestamptz FROM o WHERE c.id = o.id RETURNING c.id, o.remaining AS was, c.kind, c.plan_id),
 ins AS (INSERT INTO lst_credits (contributor_id, delta, reason, kind, plan_id, grant_id, status, created_at, updated_at)
   SELECT $1::bigint, -u.was, 'removed', u.kind, u.plan_id, u.id, 'done', $2::timestamptz, $2::timestamptz FROM u RETURNING delta)
 SELECT to_jsonb(coalesce(-(SELECT sum(delta) FROM ins), 0)::int)`

// ledgerRemove removes every remaining credit of a contributor and returns
// how many there were.
func ledgerRemove(contributorID int64, at time.Time) (int, error) {
	var n int
	if err := dbJSON(ledgerRemoveSQL, &n, contributorID, stamp(at)); err != nil {
		return 0, err
	}
	return n, nil
}

// ledgerFreeSQL grants a contributor the one free entry credit (days 0: the
// post keeps the days of its form). lst_credits_free_idx makes it once.
// $1 contributor, $2 the clock, $3 months.
const ledgerFreeSQL = `WITH ins AS (INSERT INTO lst_credits (contributor_id, delta, reason, kind, remaining, status, expires_at, created_at, updated_at)
  VALUES ($1::bigint, 1, 'free', 'entry', 1, 'done', $2::timestamptz + make_interval(months => $3::int), $2::timestamptz, $2::timestamptz)
  ON CONFLICT DO NOTHING RETURNING id)
 SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM ins))`

// ledgerGrantFree grants the free first entry credit; false when the
// contributor had it already. The caller checks the free_first_entry setting.
func ledgerGrantFree(contributorID int64, at time.Time) (bool, error) {
	var out struct {
		OK bool `json:"ok"`
	}
	if err := dbJSON(ledgerFreeSQL, &out, contributorID, stamp(at), ledgerMonths); err != nil {
		return false, err
	}
	return out.OK, nil
}

// ledgerBalanceSQL sums the unexpired remaining credits per kind. $1
// contributor, $2 the clock.
const ledgerBalanceSQL = `SELECT jsonb_build_object(
  'entry', coalesce(sum(remaining) FILTER (WHERE kind = 'entry'), 0)::int,
  'feature', coalesce(sum(remaining) FILTER (WHERE kind = 'feature'), 0)::int,
  'until', min(expires_at))
 FROM lst_credits WHERE contributor_id = $1::bigint AND remaining > 0 AND expires_at > $2::timestamptz`

// ledgerBalanceRow is a contributor's credits left and when the soonest
// expire (nil without any).
type ledgerBalanceRow struct {
	Entry   int        `json:"entry"`
	Feature int        `json:"feature"`
	Until   *time.Time `json:"until"`
}

func ledgerBalance(contributorID int64, at time.Time) (ledgerBalanceRow, error) {
	var out ledgerBalanceRow
	err := dbJSON(ledgerBalanceSQL, &out, contributorID, stamp(at))
	return out, err
}
