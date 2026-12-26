package main

import (
	"errors"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() { handle("GET /admin/jobs/{id}", false, serveJob) }

// A delete_season job counts its matches as they vanish; the other kinds count
// the ones written.
const sqlJob = `SELECT jsonb_build_object('id', j.id, 'kind', j.kind, 'status', j.status, 'total', j.total, ` +
	`'done', CASE WHEN j.kind = 'delete_season' ` +
	`THEN greatest(j.total - (SELECT count(*) FROM fx_matches m WHERE m.job_id = j.id), 0) ` +
	`ELSE (SELECT count(*) FROM fx_matches m WHERE m.job_id = j.id AND m.sync = 'none') END, ` +
	`'failed', (SELECT count(*) FROM fx_matches m WHERE m.job_id = j.id AND m.sync = 'error'), ` +
	`'pending', (SELECT count(*) FROM fx_matches m WHERE m.job_id = j.id AND m.sync IN ('create','update','delete'))) ` +
	`FROM fx_jobs j WHERE j.id = $1`

// serveJob is the progress poll. It also does the work: up to batchMax entry
// writes per call, so a browser that keeps polling finishes the job even if the
// hourly cron has not run.
func serveJob(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	loc, _ := siteLocation(loadSettings())
	res, err := syncBatch(sqlStore{}, hostEntities{}, loc, time.Now)
	if err != nil {
		logWarn("fixtures: sync failed: " + hostCode(err))
	}
	finishWork()
	var job map[string]any
	if err := dbJSON(sqlJob, &job, id); err != nil {
		if errors.Is(err, errNoRows) {
			return notFound()
		}
		logWarn("fixtures: job query failed: " + hostCode(err))
		return unavailable()
	}
	job["limited"] = res.Limited
	return jsonReply(http.StatusOK, job)
}

const (
	sqlJobTotal = `UPDATE fx_jobs SET total = $2::int WHERE id = $1`
	sqlJobDrop  = `DELETE FROM fx_jobs WHERE id = $1`
)

// fixJobTotal sets the job's total to what was inserted when a concurrent
// request took some of the slots in between.
func fixJobTotal(id int64, planned, inserted int) {
	if planned == inserted {
		return
	}
	if err := dbExec(sqlJobTotal, id, inserted); err != nil {
		logWarn("fixtures: job total failed: " + hostCode(err))
	}
}

// dropEmptyJob removes a job that got no matches, so no progress bar hangs.
func dropEmptyJob(id int64) {
	if err := dbExec(sqlJobDrop, id); err != nil {
		logWarn("fixtures: job drop failed: " + hostCode(err))
	}
}
