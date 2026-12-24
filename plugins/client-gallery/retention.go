package main

import (
	"time"

	"hatamoto.dev/sdk"
)

// Bounds of one retention run. The cron default timeout is 10 s.
const (
	retainBatch     = 200
	retentionBudget = 7 * time.Second
)

// Retention statements, one batch per call. $1 is the cut-off (RFC 3339): galleries closed before it are past
// retention; $2 the batch size. A gallery that never closed is never selected.
const (
	// sqlRetainVisitors deletes visitors; their picks, notes, sends, downloads, visits, sessions and mail log rows cascade.
	sqlRetainVisitors = `DELETE FROM cg_visitors WHERE id IN (SELECT v.id FROM cg_visitors v JOIN cg_galleries g ON g.id = v.gallery_id
  WHERE g.closed_at < $1::timestamptz ORDER BY v.id LIMIT $2::int)`
	// sqlRetainDownloads deletes the downloads left, those without a visitor.
	sqlRetainDownloads = `DELETE FROM cg_downloads WHERE id IN (SELECT d.id FROM cg_downloads d JOIN cg_galleries g ON g.id = d.gallery_id
  WHERE g.closed_at < $1::timestamptz ORDER BY d.id LIMIT $2::int)`
	// sqlRetainMailLog deletes the mail log rows left, those of the client.
	sqlRetainMailLog = `DELETE FROM cg_mail_log WHERE id IN (SELECT m.id FROM cg_mail_log m JOIN cg_galleries g ON g.id = m.gallery_id
  WHERE g.closed_at < $1::timestamptz ORDER BY m.id LIMIT $2::int)`
)

// retentionJob deletes the visitor data of galleries closed more than retention_months ago and keeps the gallery,
// its sets and files. It works in bounded batches, stops at its time budget, goes on where it stopped next run,
// and never returns an error.
func retentionJob(sdk.CronEvent) error {
	deadline := now().Add(retentionBudget)
	over := func() bool { return !now().Before(deadline) }
	cut := now().UTC().AddDate(0, -loadSettings().RetentionMonths, 0).Format(time.RFC3339)
	for _, step := range []struct{ name, sql string }{
		{"visitors", sqlRetainVisitors}, {"downloads", sqlRetainDownloads}, {"mail_log", sqlRetainMailLog},
	} {
		for !over() {
			n, err := dbExecN(step.sql, cut, retainBatch)
			if err != nil {
				warnLog("retention "+step.name+" failed", err)
				break
			}
			if n < retainBatch {
				break
			}
		}
	}
	return nil
}
