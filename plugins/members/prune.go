package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("prune", onPrune) }

const (
	pruneBatch = 1000
	// pruneStepBudget stops one step that still finds full batches; five steps
	// stay well under the 10 s cron limit.
	pruneStepBudget = 1500 * time.Millisecond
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
// returns an error.
func onPrune(sdk.CronEvent) error {
	t := now()
	s, err := loadSettings()
	if err != nil {
		logWarn("prune: settings " + hostCode(err))
	} else {
		pruneStep("members", sqlPruneMembers, t.AddDate(0, -s.retention(), 0))
		pruneStep("pending", sqlPrunePending, t.Add(-pendingTTL))
	}
	pruneStep("tokens", sqlPruneTokens, t.Add(-tokenTTL))
	pruneStep("sessions", sqlPruneSessions, t)
	pruneStep("counters", sqlPruneCounters, windowStart())
	return nil
}

// pruneStep runs one delete in batches until a short batch (nothing expired is
// left) or the step's time budget is spent; the next hour continues.
func pruneStep(step, sql string, cutoff time.Time) {
	for deadline := now().Add(pruneStepBudget); now().Before(deadline); {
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
