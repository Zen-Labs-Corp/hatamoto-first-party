package main

import (
	"fmt"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// The hourly upkeep: send the queued mail and clear what has no use any more.
// It stays inside 8 seconds of the 10 second hook timeout (D10). Done and
// reviewed responses are not touched here.

const (
	upkeepBudget = 8 * time.Second
	mailBudget   = 6 * time.Second
	mailPerRun   = 200
	purgeBatch   = 500
)

func init() {
	guest.OnCron(cronUpkeep, func(sdk.CronEvent) error {
		runUpkeep()
		return nil
	})
}

// purge is one batch delete: $1 is now, $2 the batch size. The mail purge
// drops what is over 3 days old.
type purge struct{ name, sql string }

var purges = []purge{
	{"mail purge", `DELETE FROM pti_mail_queue WHERE id IN (
  SELECT id FROM pti_mail_queue WHERE created_at < $1::timestamptz - interval '3 days' LIMIT $2::int)`},
	{"draft purge", `DELETE FROM pti_responses WHERE id IN (
  SELECT id FROM pti_responses WHERE status = 'started' AND draft_until < $1::timestamptz LIMIT $2::int)`},
	{"link purge", `DELETE FROM pti_links WHERE id IN (
  SELECT id FROM pti_links WHERE expires_at < $1::timestamptz LIMIT $2::int)`},
	{"previous key purge", `DELETE FROM pti_meta WHERE key = 'link-key-prev'
  AND rotated_at < $1::timestamptz - interval '24 hours' AND $2::int > 0`},
	{"person purge", `DELETE FROM pti_people WHERE id IN (
  SELECT q.id FROM pti_people q
  WHERE q.created_at < $1::timestamptz AND NOT EXISTS (SELECT 1 FROM pti_responses r WHERE r.person = q.id)
    AND NOT EXISTS (SELECT 1 FROM pti_consents c WHERE c.person = q.id)
  LIMIT $2::int)`},
}

// runUpkeep runs the jobs one after the other. A job that fails logs its name
// and the host code, and the next one still runs.
func runUpkeep() {
	start := now()
	fail := func(job string, err error) {
		logLine(fmt.Sprintf("upkeep %s failed code=%s", job, hostCode(err)))
	}
	if err := drainMail(start.Add(mailBudget), mailPerRun); err != nil {
		fail("mail", err)
	}
	for _, p := range purges {
		for now().Before(start.Add(upkeepBudget)) {
			n, err := dbExecN(p.sql, now().UTC().Format(time.RFC3339Nano), purgeBatch)
			if err != nil {
				fail(p.name, err)
				break
			}
			if n < purgeBatch {
				break
			}
		}
	}
}
