package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("prune", onPrune) }

const (
	pruneBatch = 1000
	// pruneBudget is the time one run may spend starting batches, across all
	// steps; the 10 s cron limit leaves room for the batch in flight.
	pruneBudget = 6 * time.Second
	// pendingTTL is how long a member who never confirmed, or a payment nobody
	// claimed, is kept.
	pendingTTL = 30 * 24 * time.Hour
	// stripeEventTTL is how long a processed Stripe event id (and a one-time
	// Checkout return claim) is kept.
	stripeEventTTL = 90 * 24 * time.Hour
)

// Each statement deletes at most $2 rows, picked by a subselect, so one run
// stays bounded. Deleting a member removes its consents, tokens, sessions,
// saved posts, events and segments with it (ON DELETE CASCADE).
const (
	// A member is kept while it holds or recently held a plan: a live
	// subscription, a period that has not run out a retention ago, or a comp;
	// and while it has a pending claim whose subscription is live, because the
	// claim cascades with the member and the subscription keeps billing.
	keepPlanSQL = `coalesce(plan_status, '') NOT IN ('trialing', 'active', 'past_due', 'unpaid') ` +
		`AND (current_period_end IS NULL OR current_period_end < $1::timestamptz) ` +
		`AND (comp_until IS NULL OR comp_until < $1::timestamptz) ` +
		`AND NOT (comp_tier IS NOT NULL AND comp_until IS NULL) ` +
		`AND NOT EXISTS (SELECT 1 FROM pending_claims c WHERE c.member_id = members.id AND NOT (c.` + claimEnded + `))`
	// onNoListSQL: the member is on no email list.
	onNoListSQL = `NOT EXISTS (SELECT 1 FROM member_segments ms JOIN segments g ON g.id = ms.segment_id ` +
		`WHERE ms.member_id = members.id AND g.kind = 'list')`
	// goneSQL is a member whose status stays active (it gates web access, D29)
	// but who left the newsletter: an unsubscribe link (the prefs/unsubscribe
	// event, which unsubscribe writes and nothing prunes), or a paid plan that
	// ended while the site has lists and the member is on none. A member still
	// on a list is a reader and is kept.
	goneSQL = `(status = 'active' AND ` + onNoListSQL + ` AND (` +
		`EXISTS (SELECT 1 FROM events e WHERE e.member_id = members.id AND e.kind = 'prefs' AND e.ref = 'unsubscribe') ` +
		`OR (coalesce(plan_status, '') IN ('canceled', 'incomplete_expired') AND EXISTS (SELECT 1 FROM segments WHERE kind = 'list'))))`
	sqlPruneMembers = `DELETE FROM members WHERE id IN (SELECT id FROM members WHERE (status IN ('unsubscribed', 'lapsed') OR ` + goneSQL + `) ` +
		`AND last_active_at < $1::timestamptz AND ` + keepPlanSQL + ` LIMIT $2::int)`
	sqlPrunePending = `DELETE FROM members WHERE id IN (SELECT id FROM members WHERE status = 'pending' AND created_at < $1::timestamptz ` +
		`AND ` + keepPlanSQL + ` LIMIT $2::int)`
	sqlPruneTokens = `DELETE FROM sign_in_tokens WHERE token_hash IN (SELECT token_hash FROM sign_in_tokens WHERE created_at < $1::timestamptz LIMIT $2::int)`
	// sqlPruneSessions drops sessions that have expired.
	sqlPruneSessions = `DELETE FROM sessions WHERE id_hash IN (SELECT id_hash FROM sessions WHERE expires_at < $1::timestamptz LIMIT $2::int)`
	// sqlPruneStripeEvents drops the processed-event ledger after stripeEventTTL,
	// well past the time Stripe retries a delivery.
	sqlPruneStripeEvents = `DELETE FROM stripe_events WHERE event_id IN (SELECT event_id FROM stripe_events WHERE received_at < $1::timestamptz LIMIT $2::int)`
)

// onPrune is the hourly retention job. It fails open: every step logs its own
// failure by name and host code and the next step still runs; it never
// returns an error. One deadline covers the whole run; each step gets an equal
// share of what is left, so a backlog in one step cannot starve the others.
func onPrune(sdk.CronEvent) error {
	t := now()
	deadline := t.Add(pruneBudget)
	type step struct {
		name, sql string
		cutoff    time.Time
	}
	var steps []step
	s, err := loadSettings()
	if err != nil {
		logWarn("prune: settings " + hostCode(err))
	} else {
		steps = append(steps,
			step{"members", sqlPruneMembers, t.AddDate(0, -s.retention(), 0)},
			step{"pending", sqlPrunePending, t.Add(-pendingTTL)})
	}
	steps = append(steps,
		step{"tokens", sqlPruneTokens, t.Add(-tokenTTL)},
		step{"claims", sqlPruneClaims, t.Add(-pendingTTL)},
		step{"sessions", sqlPruneSessions, t},
		step{"stripe_events", sqlPruneStripeEvents, t.Add(-stripeEventTTL)},
		step{"counters", sqlPruneCounters, windowStart()},
		step{"sends", sqlPruneSends, t.AddDate(0, -13, 0)},
		step{"webhook_events", sqlPruneHookEvents, t.Add(-30 * 24 * time.Hour)},
		step{"import rows", sqlPruneImportRows, t.Add(-importRowsTTL)},
		step{"import runs", sqlPruneImportRuns, t.AddDate(0, -13, 0)},
		step{"snapshots", sqlPruneSnapshots, t.AddDate(0, -36, 0)})
	for i, st := range steps {
		share := deadline.Sub(now()) / time.Duration(len(steps)-i)
		pruneStep(st.name, st.sql, st.cutoff, now().Add(share))
	}
	var stuck int
	if err := dbJSON(sqlStuckClaims, &stuck, timeArg(t.Add(-pendingTTL))); err != nil {
		logWarn("prune: stuck claims " + hostCode(err))
	} else if stuck > 0 {
		logWarn("prune: payments older than 30 days still wait for a sign-in; see the Tiers tab")
	}
	return nil
}

// pruneStep runs one delete in batches until a short batch (nothing expired is
// left) or the step's deadline passes; the next hour continues.
func pruneStep(step, sql string, cutoff, deadline time.Time) {
	for now().Before(deadline) {
		n, err := dbExecN(sql, timeArg(cutoff), pruneBatch)
		if err != nil {
			logWarn("prune: " + step + " " + hostCode(err))
			return
		}
		if n < pruneBatch {
			return
		}
	}
}
