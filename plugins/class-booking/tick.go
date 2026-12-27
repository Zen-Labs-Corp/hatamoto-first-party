package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// tickBudget is how long one run may start new work. It is only checked
// between statements, so the hook limit must leave room for the one that
// starts last.
const tickBudget = 8 * time.Second

func init() {
	guest.OnCron("tick", func(sdk.CronEvent) error {
		tick(tickBudget)
		return nil
	})
}

// releaseHoldsSQL frees the places of holds that ran out. The plan units a
// hold spent come back in the sweep that follows (returnAllowance(0)); the
// credit side of a card hold belongs to the lane that makes holds.
const releaseHoldsSQL = `UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), updated_at = now()
 WHERE id IN (SELECT id FROM cb_bookings WHERE status = 'held' AND hold_expires_at <= now() ORDER BY id LIMIT 500)`

// dueSessionsSQL lists the sessions that have a place free, a waitlist and
// time left before the cutoff, soonest first. $1 cutoff minutes.
const dueSessionsSQL = `SELECT COALESCE(jsonb_agg(d.id ORDER BY d.starts_at, d.id), '[]'::jsonb) FROM (
 SELECT s.id, s.starts_at FROM cb_sessions s
 WHERE s.status = 'scheduled' AND s.starts_at - make_interval(mins => $1::int) > now()
   AND EXISTS (SELECT 1 FROM cb_waitlist w WHERE w.session_id = s.id) AND ` + spacesLeftExpr + ` > 0
 ORDER BY s.starts_at, s.id LIMIT 50) d`

// housekeeping is the upkeep statements, in order, each bounded to 500 rows.
var housekeeping = []struct{ name, sql string }{
	{"sign-in links", `DELETE FROM cb_signin_tokens WHERE id IN (SELECT id FROM cb_signin_tokens WHERE expires_at <= now() ORDER BY id LIMIT 500)`},
	{"sessions", `DELETE FROM cb_auth_sessions WHERE id IN (SELECT id FROM cb_auth_sessions WHERE expires_at <= now() ORDER BY id LIMIT 500)`},
	{"counters", `DELETE FROM cb_rate_counters WHERE (key, window_start) IN (SELECT key, window_start FROM cb_rate_counters WHERE window_start < now() - interval '2 hours' LIMIT 500)`},
	{"waitlists", `DELETE FROM cb_waitlist WHERE id IN (SELECT w.id FROM cb_waitlist w JOIN cb_sessions s ON s.id = w.session_id
 WHERE s.starts_at <= now() OR s.status = 'cancelled' ORDER BY w.id LIMIT 500)`},
	// Addresses typed into the sign-in form that never came back: a row that
	// never signed in, has no name, phone or payment id, nothing attached and
	// is older than two days. A customer a desk made has a name.
	{"strangers", `DELETE FROM cb_customers WHERE id IN (SELECT c.id FROM cb_customers c
 WHERE c.signed_in_at IS NULL AND c.name = '' AND c.phone IS NULL AND c.stripe_customer_id IS NULL AND c.anonymised_at IS NULL
   AND c.created_at < now() - interval '48 hours'
   AND NOT EXISTS (SELECT 1 FROM cb_bookings x WHERE x.customer_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM cb_waitlist x WHERE x.customer_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM cb_credits x WHERE x.customer_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM cb_purchases x WHERE x.customer_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM cb_memberships x WHERE x.customer_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM cb_terms_acceptances x WHERE x.customer_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM cb_auth_sessions x WHERE x.customer_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM cb_signin_tokens x WHERE x.customer_id = c.id)
 ORDER BY c.id LIMIT 500)`},
}

// tick is the one-minute upkeep: release holds that ran out, promote the
// waitlists into free places, then clean up. Each step stops when the budget
// is used and swallows its own error: the next run starts again, and the cron
// never fails.
func tick(budget time.Duration) {
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	if over() {
		return
	}
	if err := dbExec(releaseHoldsSQL); err != nil {
		logStep("tick holds", err)
	}
	if !over() {
		returnAllowance(0) // plan units of every cancelled hold or booking not given back yet
	}
	if !over() {
		if err := promoteDue(over); err != nil {
			logStep("tick promote", err)
		}
	}
	if !over() {
		dayTick(over, newDeadline(deadline.Sub(now())))
	}
	for _, h := range housekeeping {
		if over() {
			return
		}
		if err := dbExec(h.sql); err != nil {
			logStep("tick "+h.name, err)
		}
	}
}

// promoteDue promotes the waitlist of every session that has a place free.
func promoteDue(over func() bool) error {
	s, err := loadSettings()
	if err != nil {
		logStep("tick settings", err) // promoting on the default cutoff and terms would be wrong
		return nil
	}
	var ids []int64
	if err := dbJSON(dueSessionsSQL, &ids, s.WaitlistCutoffMinutes); err != nil {
		return err
	}
	for _, id := range ids {
		if over() {
			return nil
		}
		promoteWaiters(id, s, 50, over)
	}
	return nil
}
