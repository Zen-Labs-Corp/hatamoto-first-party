package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("snapshot", onSnapshot) }

// SQL fragments shared with the insights routes. $1 is the current time.
const (
	// memberCond: a member who can be mailed or signed in (001_init.sql status).
	memberCond = "m.status IN ('active','unsubscribed')"
	// paidCond: a subscription that bills now; trialing does not count.
	paidCond = "m.tier_slug IS NOT NULL AND m.plan_status IN ('active','past_due')"
	// compCond is compLiveSQL for $1.
	compCond = "((m.comp_until IS NOT NULL AND $1::timestamptz < m.comp_until) " +
		"OR (m.comp_tier IS NOT NULL AND m.comp_tier <> '' AND m.comp_until IS NULL))"
	// mrrExpr is the monthly equivalent of one paid member: the tier's synced
	// Stripe price for the member's interval, else the owner-set amount.
	mrrExpr = "CASE m.plan_interval WHEN 'year' THEN round(coalesce(t.annual_price_amount, t.annual_amount) / 12.0) " +
		"WHEN 'quarter' THEN round(coalesce(t.quarterly_price_amount, t.quarterly_amount) / 3.0) " +
		"WHEN 'month' THEN coalesce(t.monthly_price_amount, t.monthly_amount) END"
	// churnedCond: a plan that ended in [$2, $3): the terminal status canceled, stamped in that window
	// (a canceled subscription gets no later event). Not counted: unpaid (a dunning state that ends in
	// canceled, which would be counted twice, or recovers), incomplete_expired (never paid), and a plan
	// an import wrote that had ended already. That plan carries the time of the dry run's Stripe read,
	// which is not later than the member's creation at commit, while any later Stripe event is; so the
	// rule does not depend on which UTC day the commit ran. A trial that is cancelled unpaid counts
	// (the members table cannot tell it from a paid plan that ended).
	churnedCond = "m.plan_status = 'canceled' " +
		"AND m.plan_event_at >= $2::timestamptz AND m.plan_event_at < $3::timestamptz " +
		"AND NOT (m.added_by = 'import' AND m.plan_event_at <= m.created_at)"
)

// sqlMRR answers, per currency, the monthly recurring revenue of the paid
// members who hold no live comp (arg $1 = now), biggest group first. estimated
// is true when some member's interval is unknown, so a fallback amount stood in.
const sqlMRR = "SELECT coalesce(jsonb_agg(x ORDER BY x.n DESC, x.currency), '[]'::jsonb) FROM (" +
	"SELECT upper(coalesce(nullif(t.price_currency, ''), t.currency)) AS currency, " +
	"sum(coalesce(" + mrrExpr + ", t.monthly_amount, round(t.quarterly_amount / 3.0), round(t.annual_amount / 12.0)))::bigint AS minor, " +
	"bool_or(" + mrrExpr + " IS NULL) AS estimated, count(*) AS n " +
	"FROM members m JOIN tiers t ON t.slug = m.tier_slug WHERE " + paidCond + " AND NOT " + compCond + " GROUP BY 1) x"

// sqlSnapshotUpsert writes today's row in one statement: $1 now, $2 and $3 the
// UTC day bounds, $4 the day, $5 currency, $6 mrr minor, $7 estimated.
// new_paid is the paid change since the day before plus the members who left,
// 0 without a day before.
const sqlSnapshotUpsert = "WITH c AS (SELECT count(*) FILTER (WHERE " + memberCond + ") AS members, " +
	"count(*) FILTER (WHERE " + paidCond + ") AS paid, " +
	"count(*) FILTER (WHERE " + compCond + " AND NOT (" + paidCond + ")) AS comp, " +
	"count(*) FILTER (WHERE " + churnedCond + ") AS churned FROM members m) " +
	"INSERT INTO snapshots (day, members, paid, free, comp, mrr_minor, currency, mrr_estimated, churned, new_paid, updated_at) " +
	"SELECT $4::date, c.members, c.paid, greatest(0, c.members - c.paid - c.comp), c.comp, $6::bigint, $5::text, $7::boolean, c.churned, " +
	"greatest(0, c.paid - coalesce((SELECT p.paid FROM snapshots p WHERE p.day = $4::date - 1), c.paid + c.churned) + c.churned), " +
	"$1::timestamptz FROM c " +
	"ON CONFLICT (day) DO UPDATE SET members = EXCLUDED.members, paid = EXCLUDED.paid, free = EXCLUDED.free, comp = EXCLUDED.comp, " +
	"mrr_minor = EXCLUDED.mrr_minor, currency = EXCLUDED.currency, mrr_estimated = EXCLUDED.mrr_estimated, " +
	"churned = EXCLUDED.churned, new_paid = EXCLUDED.new_paid, updated_at = EXCLUDED.updated_at"

// sqlFinaliseYesterday recounts the churn of a finished day ($4, bounds $2 and
// $3) and derives new_paid from it. The count never goes below what the day
// already holds: a member who left and came back is no longer in the window.
const sqlFinaliseYesterday = "WITH c AS (SELECT count(*) AS n FROM members m WHERE " + churnedCond + ") " +
	"UPDATE snapshots s SET churned = greatest(s.churned, c.n), " +
	"new_paid = greatest(0, s.paid - coalesce((SELECT p.paid FROM snapshots p WHERE p.day = $4::date - 1), s.paid + greatest(s.churned, c.n)) + greatest(s.churned, c.n)), " +
	"updated_at = $1::timestamptz FROM c WHERE s.day = $4::date"

const snapshotDayLayout = "2006-01-02"

// mrrRow is one currency of the sqlMRR answer.
type mrrRow struct {
	Currency  string `json:"currency"`
	Minor     int64  `json:"minor"`
	Estimated bool   `json:"estimated"`
	N         int64  `json:"n"`
}

// onSnapshot is the hourly snapshot job. It fails open: a failing step is
// logged by name and host code, and the job returns nil.
func onSnapshot(sdk.CronEvent) error {
	_ = snapshotOnce(now())
	return nil
}

// snapshotOnce writes the row of t's UTC day (the same row on every run that
// day) and finalises the day before. It returns the first failure, already
// logged.
func snapshotOnce(t time.Time) error {
	t = t.UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	next := day.AddDate(0, 0, 1)
	var first error
	fail := func(step string, err error) {
		logWarn("snapshot: " + step + " " + hostCode(err))
		if first == nil {
			first = err
		}
	}
	var mrr []mrrRow
	if err := dbJSON(sqlMRR, &mrr, timeArg(t)); err != nil {
		// Without the MRR a row would overwrite a good value with a zero.
		fail("mrr", err)
	} else {
		head := mrrRow{} // the currency with most members
		if len(mrr) > 0 {
			head = mrr[0]
		}
		if err := dbExec(sqlSnapshotUpsert, timeArg(t), timeArg(day), timeArg(next), day.Format(snapshotDayLayout),
			head.Currency, head.Minor, head.Estimated); err != nil {
			fail("today", err)
		}
	}
	prev := day.AddDate(0, 0, -1)
	if err := dbExec(sqlFinaliseYesterday, timeArg(t), timeArg(prev), timeArg(day), prev.Format(snapshotDayLayout)); err != nil {
		fail("yesterday", err)
	}
	return first
}
