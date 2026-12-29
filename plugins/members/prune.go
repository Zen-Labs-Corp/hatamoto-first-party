package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("prune", onPrune) }

// deliveryRunMonths is how long a delivery run, and with it its items and the
// addresses they snapshot, is kept after its date.
const deliveryRunMonths = 24

// sqlPruneDeliveryRuns deletes runs dated before the UTC day of $1; their items cascade.
const sqlPruneDeliveryRuns = `DELETE FROM delivery_runs WHERE id IN (SELECT id FROM delivery_runs WHERE date < ($1::timestamptz AT TIME ZONE 'UTC')::date LIMIT $2::int)`

// sqlPruneDelivery clears the delivery choice and address of members whose plan
// ended before $1 (the retention cutoff) and who hold no live comp, whether or
// not they stay on a list: the address is kept at most retention() months after
// the plan ends. It does not delete the member.
const sqlPruneDelivery = `UPDATE members SET fulfilment = NULL, delivery_address = NULL WHERE id IN (SELECT id FROM members ` +
	`WHERE (fulfilment IS NOT NULL OR delivery_address IS NOT NULL) ` +
	`AND coalesce(plan_status, '') NOT IN ('trialing', 'active', 'past_due', 'unpaid') ` +
	`AND (current_period_end IS NULL OR current_period_end < $1::timestamptz) ` +
	`AND (comp_until IS NULL OR comp_until < $1::timestamptz) ` +
	`AND NOT (comp_tier IS NOT NULL AND comp_until IS NULL) LIMIT $2::int)`

const (
	pruneBatch = 1000
	// pruneBudget is the time one run may spend starting batches, across all
	// steps; the 10 s cron limit leaves room for the batch in flight.
	pruneBudget = 6 * time.Second
	// pendingTTL is how long a member who never confirmed, or a payment nobody
	// claimed, is kept.
	pendingTTL = 30 * 24 * time.Hour
	// unpaidOrderTTL is how long an order that is provably unpaid is kept: an
	// expired one (Stripe or the site ended the Checkout), or an open one that
	// never got a Checkout session. An open order with a session id may have been
	// paid in Stripe and never settled here (a webhook outage, a session mismatch),
	// so it is never pruned early and keeps the normal order retention.
	unpaidOrderTTL = 30 * 24 * time.Hour
	// stripeEventTTL is how long a processed Stripe event id (and a one-time
	// Checkout return claim) is kept.
	stripeEventTTL = 90 * 24 * time.Hour
)

// sqlPrunePeople deletes people (their answers and consents cascade) whose
// membership ended before $1 (peopleRetentionSeasons years ago): no live plan,
// no comp, the period or comp end, or when never paid the last change, before
// the cutoff. A member row with people is kept by keepPlanSQL until then.
const sqlPrunePeople = `DELETE FROM people WHERE id IN (SELECT p.id FROM people p JOIN members m ON m.id = p.member_id WHERE ` +
	`coalesce(m.plan_status, '') NOT IN ('trialing', 'active', 'past_due', 'unpaid') AND NOT (m.comp_tier IS NOT NULL AND m.comp_until IS NULL) ` +
	`AND coalesce(greatest(m.current_period_end, m.comp_until), p.updated_at) < $1::timestamptz AND p.updated_at < $1::timestamptz LIMIT $2::int)`

// sqlPrunePayerAnswers deletes the answers asked once per membership (no person,
// so they do not cascade with a person; sealed ones included) when the membership
// ended before $1, by the same rule as sqlPrunePeople. A membership that never
// paid ages from its last activity.
const sqlPrunePayerAnswers = `DELETE FROM person_answers WHERE id IN (SELECT a.id FROM person_answers a JOIN members m ON m.id = a.member_id WHERE a.person_id IS NULL AND ` +
	`coalesce(m.plan_status, '') NOT IN ('trialing', 'active', 'past_due', 'unpaid') AND NOT (m.comp_tier IS NOT NULL AND m.comp_until IS NULL) ` +
	`AND coalesce(greatest(m.current_period_end, m.comp_until), m.last_active_at) < $1::timestamptz LIMIT $2::int)`

// sealOpensMonths is how long the log of sealed openings is kept; it holds no name.
const sealOpensMonths = 24

// sqlPruneSealOpens deletes log rows older than $1.
const sqlPruneSealOpens = `DELETE FROM seal_opens WHERE id IN (SELECT id FROM seal_opens WHERE at < $1::timestamptz LIMIT $2::int)`

// Each statement deletes at most $2 rows, picked by a subselect, so one run
// stays bounded. Deleting a member removes its consents, tokens, sessions,
// saved posts, events, segments, course enrolments, progress and certificates,
// directory listings with their values and consents
// with it (ON DELETE CASCADE); its course orders stay with the contact data
// blanked, until the order retention ends. The member statements take the
// order cutoff as $3.
const (
	// A member is kept while it holds or recently held a plan: a live
	// subscription, a period that has not run out a retention ago, or a comp;
	// and while it has a pending claim whose subscription is live, because the
	// claim cascades with the member and the subscription keeps billing. It is
	// also kept while it has a course enrolment that has not ended or been
	// revoked, a course order paid inside the order retention ($3; an open or expired
	// checkout was never paid and does not count) or a certificate issued inside
	// the same order retention ($3): the student's name and address and the
	// certificate go together when it ends.
	keepPlanSQL = `coalesce(plan_status, '') NOT IN ('trialing', 'active', 'past_due', 'unpaid') ` +
		`AND (current_period_end IS NULL OR current_period_end < $1::timestamptz) ` +
		`AND (comp_until IS NULL OR comp_until < $1::timestamptz) ` +
		`AND NOT (comp_tier IS NOT NULL AND comp_until IS NULL) ` +
		`AND NOT EXISTS (SELECT 1 FROM pending_claims c WHERE c.member_id = members.id AND NOT (c.` + claimEnded + `)) ` +
		`AND NOT EXISTS (SELECT 1 FROM course_enrolments e WHERE e.member_id = members.id AND e.revoked_at IS NULL AND (e.ends_at IS NULL OR e.ends_at >= $1::timestamptz)) ` +
		`AND NOT EXISTS (SELECT 1 FROM course_orders o WHERE o.member_id = members.id AND o.paid_at >= $3::timestamptz) ` +
		`AND NOT EXISTS (SELECT 1 FROM course_certificates k WHERE k.member_id = members.id AND k.issued_at >= $3::timestamptz) ` +
		`AND NOT EXISTS (SELECT 1 FROM people pp WHERE pp.member_id = members.id)`
	// The member statements pick a batch of ids, blank the contact data of the
	// course orders of those members, then delete the members.
	pruneMembersHead = `WITH p AS (SELECT id FROM members WHERE `
	pruneMembersTail = ` LIMIT $2::int), o AS (UPDATE course_orders SET email = '', name = '' WHERE member_id IN (SELECT id FROM p)) ` +
		`DELETE FROM members WHERE id IN (SELECT id FROM p)`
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
	sqlPruneMembers = pruneMembersHead + `(status IN ('unsubscribed', 'lapsed') OR ` + goneSQL + `) ` +
		`AND last_active_at < $1::timestamptz AND ` + keepPlanSQL + pruneMembersTail
	sqlPrunePending = pruneMembersHead + `status = 'pending' AND created_at < $1::timestamptz AND ` + keepPlanSQL + pruneMembersTail
	// sqlPruneOrders drops course orders past the tax retention ($1), and orders
	// that are provably unpaid (expired, or open with no Checkout session) created
	// before $3.
	sqlPruneOrders = `DELETE FROM course_orders WHERE id IN (SELECT id FROM course_orders ` +
		`WHERE coalesce(paid_at, created_at) < $1::timestamptz ` +
		`OR (paid_at IS NULL AND (status = 'expired' OR (status = 'open' AND stripe_session_id IS NULL)) AND created_at < $3::timestamptz) LIMIT $2::int)`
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
		extra     []any
	}
	var steps []step
	s, err := loadSettings()
	if err != nil {
		logWarn("prune: settings " + hostCode(err))
	} else {
		orderCutoff := t.AddDate(-s.orderYears(), 0, 0)
		steps = append(steps,
			step{"members", sqlPruneMembers, t.AddDate(0, -s.retention(), 0), []any{timeArg(orderCutoff)}},
			step{"people", sqlPrunePeople, t.AddDate(-s.peopleRetentionSeasons(), 0, 0), nil},
			step{"payer answers", sqlPrunePayerAnswers, t.AddDate(-s.peopleRetentionSeasons(), 0, 0), nil},
			step{"delivery details", sqlPruneDelivery, t.AddDate(0, -s.retention(), 0), nil},
			step{"pending", sqlPrunePending, t.Add(-pendingTTL), []any{timeArg(orderCutoff)}},
			step{"orders", sqlPruneOrders, orderCutoff, []any{timeArg(t.Add(-unpaidOrderTTL))}})
	}
	steps = append(steps,
		step{"tokens", sqlPruneTokens, t.Add(-tokenTTL), nil},
		step{"claims", sqlPruneClaims, t.Add(-pendingTTL), nil},
		step{"sessions", sqlPruneSessions, t, nil},
		step{"stripe_events", sqlPruneStripeEvents, t.Add(-stripeEventTTL), nil},
		step{"counters", sqlPruneCounters, windowStart(), nil},
		step{"sends", sqlPruneSends, t.AddDate(0, -13, 0), nil},
		step{"webhook_events", sqlPruneHookEvents, t.Add(-30 * 24 * time.Hour), nil},
		step{"import rows", sqlPruneImportRows, t.Add(-importRowsTTL), nil},
		step{"import runs", sqlPruneImportRuns, t.AddDate(0, -13, 0), nil},
		step{"snapshots", sqlPruneSnapshots, t.AddDate(0, -36, 0), nil},
		step{"delivery runs", sqlPruneDeliveryRuns, t.AddDate(0, -deliveryRunMonths, 0), nil},
		step{"seal opens", sqlPruneSealOpens, t.AddDate(0, -sealOpensMonths, 0), nil})
	for i, st := range steps {
		share := deadline.Sub(now()) / time.Duration(len(steps)-i)
		pruneStep(st.name, st.sql, st.cutoff, now().Add(share), st.extra...)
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
func pruneStep(step, sql string, cutoff, deadline time.Time, extra ...any) {
	for now().Before(deadline) {
		n, err := dbExecN(sql, append([]any{timeArg(cutoff), pruneBatch}, extra...)...)
		if err != nil {
			logWarn("prune: " + step + " " + hostCode(err))
			return
		}
		if n < pruneBatch {
			return
		}
	}
}
