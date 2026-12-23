package main

import (
	"time"

	"hatamoto.dev/sdk"
)

const (
	purgeBatch    = 200
	purgeBatches  = 5
	hookEventDays = 30
)

// The statements of the daily purge. Deleting a request cascades to its events,
// quotes, versions, lines, acceptances, payments, follow-ups and review mail row.
// A customer who opted out is kept without a request: erasing the row would
// forget the opt-out and let a later request mail them again.
const (
	purgeOpenSQL = `DELETE FROM requests WHERE id IN (SELECT id FROM requests
  WHERE status IN ('new','quoted','lost') AND updated_at < $1::timestamptz ORDER BY id LIMIT $2::int)`
	purgeAcceptedSQL = `DELETE FROM requests WHERE id IN (SELECT id FROM requests
  WHERE status IN ('accepted','done') AND updated_at < $1::timestamptz ORDER BY id LIMIT $2::int)`
	purgeHookEventsSQL = `DELETE FROM webhook_events WHERE event_id IN (SELECT event_id FROM webhook_events
  WHERE received_at < $1::timestamptz ORDER BY received_at LIMIT $2::int)`
	purgeOrphansSQL = `DELETE FROM customers WHERE id IN (SELECT c.id FROM customers c
  WHERE c.last_request_at < $1::timestamptz AND c.opted_out_at IS NULL AND NOT EXISTS (SELECT 1 FROM requests r WHERE r.customer_id = c.id)
  ORDER BY c.id LIMIT $2::int)`
)

// onCronPurge is the daily retention job. Cut-offs come from the plugin clock so
// a test can fix them. Only plugin tables are touched: photos and answers stay
// in the core form, which has its own retention_days. It works in bounded
// batches, stops when over budget, goes on where it stopped next run, and never
// fails the run for a data problem.
func onCronPurge(sdk.CronEvent) error {
	s, err := loadSettings()
	if err != nil {
		logf("warn", "quotes: purge skipped, settings unreadable")
		return nil
	}
	at, start := now().UTC(), time.Now()
	steps := []struct {
		sql string
		cut time.Time
	}{
		{purgeOpenSQL, at.AddDate(0, -s.RetentionOpenMonths, 0)},
		{purgeAcceptedSQL, at.AddDate(-s.RetentionAcceptedYears, 0, 0)},
		{purgeHookEventsSQL, at.AddDate(0, 0, -hookEventDays)},
		{purgeOrphansSQL, at.AddDate(0, 0, -1)}, // Last: it also takes the customers freed above.
	}
	for _, st := range steps {
		for range purgeBatches {
			if overBudget(start) {
				return nil
			}
			n, err := dbExecN(st.sql, st.cut, purgeBatch)
			if err != nil {
				logf("warn", "quotes: purge step failed")
				break
			}
			if n < purgeBatch {
				break
			}
		}
	}
	return nil
}
