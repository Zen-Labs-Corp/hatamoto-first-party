package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// The five delete routes are owner-only: they carry no roles in plugin.json
// and serve re-checks the role.
func init() {
	handle("POST /admin/matches/{id}/delete", true, deleteMatch)
	handle("POST /admin/seasons/{id}/delete", true, deleteSeason)
	handle("POST /admin/competitions/{id}/delete", true, deleteGuarded(competitionDelete))
	handle("POST /admin/divisions/{id}/delete", true, deleteGuarded(divisionDelete))
	handle("POST /admin/sides/{id}/delete", true, deleteGuarded(sideDelete))
}

const (
	// A match never sent to the host and not held by a running batch is just a
	// row. A claimed row is marked instead: the batch may be creating its entry.
	sqlMatchDropUnwritten = `DELETE FROM fx_matches WHERE id = $1 AND entity_id IS NULL AND create_tried_at IS NULL ` +
		`AND (claimed_until IS NULL OR claimed_until < now())`
	// Otherwise it is marked; syncBatch deletes the entry, then the row. A lease
	// held by a running write is left alone.
	sqlMatchMarkDelete = `UPDATE fx_matches SET sync = 'delete', attempts = 0, sync_error = NULL WHERE id = $1`

	sqlSeasonMarkDelete = `WITH s AS (UPDATE fx_seasons SET deleting = true WHERE id = $1 AND NOT deleting RETURNING id), ` +
		`j AS (INSERT INTO fx_jobs (kind, season_id, total, created_by) ` +
		`SELECT 'delete_season', s.id, (SELECT count(*) FROM fx_matches WHERE season_id = s.id AND entity_id IS NOT NULL), $2 ` +
		`FROM s RETURNING id), ` +
		`m AS (UPDATE fx_matches SET sync = 'delete', attempts = 0, sync_error = NULL, job_id = (SELECT id FROM j) ` +
		`WHERE season_id IN (SELECT id FROM s) RETURNING id) ` +
		`SELECT jsonb_build_object('job_id', (SELECT id FROM j))`
	sqlSeasonDropUnwritten = `DELETE FROM fx_matches WHERE season_id = $1 AND entity_id IS NULL AND create_tried_at IS NULL ` +
		`AND (claimed_until IS NULL OR claimed_until < now())`

	sqlPendingCount = `SELECT to_jsonb((SELECT count(*) FROM fx_matches WHERE sync IN ('create','update','delete')))`
)

// guardedDelete is a delete refused while fixtures still reference the row.
type guardedDelete struct {
	table, used, refusal string
}

var (
	competitionDelete = guardedDelete{"fx_competitions",
		`EXISTS (SELECT 1 FROM fx_matches WHERE competition_id = $1 OR division_id IN ` +
			`(SELECT id FROM fx_divisions WHERE competition_id = $1))`,
		"Delete or move this competition's fixtures first."}
	divisionDelete = guardedDelete{"fx_divisions",
		`EXISTS (SELECT 1 FROM fx_matches WHERE division_id = $1)`,
		"Delete or move this division's fixtures first."}
	sideDelete = guardedDelete{"fx_sides",
		`EXISTS (SELECT 1 FROM fx_matches WHERE home_side_id = $1 OR away_side_id = $1)`,
		"Delete this side's fixtures first."}
)

func (g guardedDelete) sql() string {
	return `WITH x AS (SELECT EXISTS (SELECT 1 FROM ` + g.table + ` WHERE id = $1) AS found, ` + g.used + ` AS used), ` +
		`d AS (DELETE FROM ` + g.table + ` WHERE id = $1 AND NOT (SELECT used FROM x) RETURNING id) ` +
		`SELECT jsonb_build_object('found', x.found, 'used', x.used) FROM x`
}

func deleteGuarded(g guardedDelete) func(sdk.HTTPRequest) sdk.HTTPResponse {
	query := g.sql()
	return func(r sdk.HTTPRequest) sdk.HTTPResponse {
		id, ok := pathID(r)
		if !ok {
			return notFound()
		}
		var res struct {
			Found bool `json:"found"`
			Used  bool `json:"used"`
		}
		if err := dbJSON(query, &res, id); err != nil {
			logWarn("fixtures: delete failed: " + hostCode(err))
			return unavailable()
		}
		switch {
		case !res.Found:
			return notFound()
		case res.Used:
			return failReply(http.StatusConflict, g.refusal)
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	}
}

func pendingCount() int {
	var n int
	if err := dbJSON(sqlPendingCount, &n); err != nil {
		logWarn("fixtures: pending count failed: " + hostCode(err))
	}
	return n
}

func deleteMatch(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	n, err := dbExecN(sqlMatchDropUnwritten, id)
	if err == nil && n == 0 {
		if n, err = dbExecN(sqlMatchMarkDelete, id); err == nil && n == 0 {
			return notFound()
		}
		if err == nil {
			loc, _ := siteLocation(loadSettings())
			runInlineSync(loc)
		}
	}
	if err != nil {
		logWarn("fixtures: match delete failed: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "pending": pendingCount()})
}

// deleteSeason marks the season and all its matches, then lets syncBatch
// take the entries down. The season row goes once no match is left (cron
// maintain and the job poll).
func deleteSeason(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var res struct {
		JobID *int64 `json:"job_id"`
	}
	if err := dbJSON(sqlSeasonMarkDelete, &res, id, r.User.ID); err != nil {
		logWarn("fixtures: season delete failed: " + hostCode(err))
		return unavailable()
	}
	if res.JobID == nil {
		return notFound()
	}
	if err := dbExec(sqlSeasonDropUnwritten, id); err != nil {
		logWarn("fixtures: season delete failed: " + hostCode(err))
		return unavailable()
	}
	loc, _ := siteLocation(loadSettings())
	runInlineSync(loc)
	return jsonReply(http.StatusOK, map[string]any{"job_id": *res.JobID, "pending": pendingCount()})
}
