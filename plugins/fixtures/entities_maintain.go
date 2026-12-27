package main

import (
	"hatamoto.dev/sdk"
)

const (
	sqlFinishJobs = `UPDATE fx_jobs j SET status = 'done', finished_at = now() WHERE j.status = 'running' ` +
		`AND NOT EXISTS (SELECT 1 FROM fx_matches m WHERE m.job_id = j.id AND m.sync IN ('create','update','delete')) ` +
		`AND (j.kind <> 'delete_season' OR NOT EXISTS (SELECT 1 FROM fx_matches m WHERE m.season_id = j.season_id))`
	sqlDropSeasons = `DELETE FROM fx_seasons s WHERE s.deleting AND NOT EXISTS (SELECT 1 FROM fx_matches m WHERE m.season_id = s.id)`
	// Job rows are kept 7 days after they finish (the progress list), then go.
	sqlPruneJobs = `DELETE FROM fx_jobs WHERE status = 'done' AND finished_at < now() - interval '7 days'`
)

// maintain is the hourly job: write pending matches, finish jobs, remove
// seasons whose entries are gone, prune old job rows. It never fails the run;
// the next call picks up whatever is left.
func maintain(sdk.CronEvent) error {
	loc, _ := siteLocation(loadSettings())
	runInlineSync(loc)
	finishWork()
	pruneResults()
	if err := dbExec(sqlPruneJobs); err != nil {
		logWarn("fixtures: job prune failed: " + hostCode(err))
	}
	// Matches and sides change without an admin call here (the inline sync, the season cleanup).
	standingsChanged()
	if err := dbExec(sqlCachePrune); err != nil {
		logWarn("fixtures: tables cache prune failed: " + hostCode(err))
	}
	return nil
}

// finishWork closes jobs with nothing left to write and removes a season being
// deleted once none of its matches remain. The job poll shares it.
func finishWork() {
	if err := dbExec(sqlFinishJobs); err != nil {
		logWarn("fixtures: job finish failed: " + hostCode(err))
	}
	if err := dbExec(sqlDropSeasons); err != nil {
		logWarn("fixtures: season cleanup failed: " + hostCode(err))
	}
}
