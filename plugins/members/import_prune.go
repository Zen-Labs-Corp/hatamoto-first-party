package main

import "time"

// Retention of the import and dashboard tables, in the batched shape of
// prune.go. Staged rows go after 7 days (a run deletes its own at the end),
// run records after 13 months, daily snapshots after 36 months.
const (
	importRowsTTL = 7 * 24 * time.Hour

	sqlPruneImportRows = `DELETE FROM import_rows WHERE (run_id, chunk, line) IN (SELECT run_id, chunk, line FROM import_rows WHERE created_at < $1::timestamptz LIMIT $2::int)`
	sqlPruneImportRuns = `DELETE FROM import_runs WHERE id IN (SELECT id FROM import_runs WHERE created_at < $1::timestamptz LIMIT $2::int)`
	sqlPruneSnapshots  = `DELETE FROM snapshots WHERE day IN (SELECT day FROM snapshots WHERE day < ($1::timestamptz AT TIME ZONE 'UTC')::date LIMIT $2::int)`
)
