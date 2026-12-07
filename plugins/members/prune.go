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
	// pendingTTL is how long a member who never confirmed is kept.
	pendingTTL = 30 * 24 * time.Hour
)

// Each statement deletes at most $2 rows, picked by a subselect, so one run
// stays bounded. Deleting a member removes its consents, tokens, sessions,
// saved posts, events and segments with it (ON DELETE CASCADE).
const (
	sqlPruneMembers = `DELETE FROM members WHERE id IN (SELECT id FROM members WHERE status IN ('unsubscribed', 'lapsed') AND last_active_at < $1::timestamptz LIMIT $2::int)`
	sqlPrunePending = `DELETE FROM members WHERE id IN (SELECT id FROM members WHERE status = 'pending' AND created_at < $1::timestamptz LIMIT $2::int)`
	sqlPruneTokens  = `DELETE FROM sign_in_tokens WHERE token_hash IN (SELECT token_hash FROM sign_in_tokens WHERE created_at < $1::timestamptz LIMIT $2::int)`
	// sqlPruneSessions drops sessions that have expired.
	sqlPruneSessions = `DELETE FROM sessions WHERE id_hash IN (SELECT id_hash FROM sessions WHERE expires_at < $1::timestamptz LIMIT $2::int)`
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
		step{"sessions", sqlPruneSessions, t},
		step{"counters", sqlPruneCounters, windowStart()},
		step{"sends", sqlPruneSends, t.AddDate(0, -13, 0)},
		step{"webhook_events", sqlPruneHookEvents, t.Add(-30 * 24 * time.Hour)})
	for i, st := range steps {
		share := deadline.Sub(now()) / time.Duration(len(steps)-i)
		pruneStep(st.name, st.sql, st.cutoff, now().Add(share))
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
