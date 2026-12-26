package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	handle("GET /admin/tables", false, getTables)
	handle("POST /admin/tables", false, saveManualTable)
	handle("POST /admin/deductions", false, saveDeduction)
}

const (
	maxManualRows = 40
	maxTeamName   = 80
)

const sqlDivisionDeductions = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'side_id', x.side_id, 'side', s.name, ` +
	`'points', x.points, 'reason', coalesce(x.reason, '')) ORDER BY x.created_at, x.id), '[]'::jsonb) ` +
	`FROM fx_deductions x JOIN fx_sides s ON s.id = x.side_id ` +
	`WHERE x.competition_id = (SELECT competition_id FROM fx_divisions WHERE id = $1::bigint) AND s.division_id = $1::bigint`

func getTables(r sdk.HTTPRequest) sdk.HTTPResponse {
	division, ok := queryID(r, "division")
	if !ok {
		season, _ := queryID(r, "season")
		competition, _ := queryID(r, "competition")
		list, err := listDivisions(season, competition)
		if err != nil {
			logWarn("fixtures: division list failed: " + hostCode(err))
			return unavailable()
		}
		if list == nil {
			list = []divisionRef{}
		}
		return jsonReply(http.StatusOK, map[string]any{"divisions": list})
	}
	loc, _ := siteLocation(loadSettings())
	t, err := loadDivisionData(division, loc)
	if errors.Is(err, errNoRows) {
		return notFound()
	}
	if err != nil {
		logWarn("fixtures: table load failed: " + hostCode(err))
		return unavailable()
	}
	var ded []json.RawMessage
	if err := dbJSON(sqlDivisionDeductions, &ded, division); err != nil {
		logWarn("fixtures: deductions load failed: " + hostCode(err))
		return unavailable()
	}
	manual := []map[string]any{}
	if t.Manual {
		manual = rowViews(t.Rows)
	}
	lines := t.Deductions
	if lines == nil {
		lines = []string{}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"table": map[string]any{"division_id": t.DivisionID, "competition_id": t.CompetitionID, "sides": t.Sides, "title": t.Title, "manual": t.Manual, "updated": t.Updated,
			"rows": rowViews(t.Rows), "deductions": lines},
		"manual_rows": manual,
		"deductions":  ded,
	})
}

type manualRow struct {
	Position     int    `json:"position"`
	Team         string `json:"team"`
	Played       int    `json:"played"`
	Won          int    `json:"won"`
	Drawn        int    `json:"drawn"`
	Lost         int    `json:"lost"`
	GoalsFor     int    `json:"goals_for"`
	GoalsAgainst int    `json:"goals_against"`
	Points       int    `json:"points"`
}

type manualBody struct {
	DivisionID int64       `json:"division_id"`
	UpdatedOn  string      `json:"updated_on"`
	Rows       []manualRow `json:"rows"`
}

// sqlManualTable replaces the typed-in rows of a division. The insert reads
// the delete's output, so the delete runs first and the position keys are free.
const sqlManualTable = `WITH d AS (SELECT id FROM fx_divisions WHERE id = $1::bigint), ` +
	`del AS (DELETE FROM fx_manual_rows WHERE division_id IN (SELECT id FROM d) RETURNING id), ` +
	`ins AS (INSERT INTO fx_manual_rows (division_id, position, team, played, won, drawn, lost, goals_for, goals_against, points, updated_on) ` +
	`SELECT d.id, x.position, x.team, x.played, x.won, x.drawn, x.lost, x.goals_for, x.goals_against, x.points, $3::date ` +
	`FROM d CROSS JOIN (SELECT count(*) AS n FROM del) g CROSS JOIN jsonb_to_recordset($2::jsonb) AS x(position int, team text, ` +
	`played int, won int, drawn int, lost int, goals_for int, goals_against int, points int) WHERE g.n >= 0 RETURNING id) ` +
	`SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM d), 'saved', (SELECT count(*) FROM ins))`

func between(n, lo, hi int) bool { return n >= lo && n <= hi }

func saveManualTable(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b manualBody
	if bad := adminBody(r, &b); bad != nil {
		return *bad
	}
	if b.DivisionID <= 0 {
		return badRequest("Pick a division.")
	}
	if len(b.Rows) > maxManualRows {
		return badRequest("A table has up to 40 rows.")
	}
	var updated any
	if len(b.Rows) > 0 || b.UpdatedOn != "" {
		if _, err := time.Parse("2006-01-02", b.UpdatedOn); err != nil {
			return badRequest("Give the date as 2026-08-15.")
		}
		updated = b.UpdatedOn
	}
	seen := map[int]bool{}
	for i := range b.Rows {
		row := &b.Rows[i]
		team, ok := cleanText(row.Team, maxTeamName)
		if !ok || team == "" {
			return badRequest("Each team name is 1 to 80 characters.")
		}
		row.Team = team
		if !between(row.Position, 1, 999) || seen[row.Position] {
			return badRequest("Positions are different numbers from 1 to 999.")
		}
		seen[row.Position] = true
		if !between(row.Played, 0, 999) || !between(row.Won, 0, 999) || !between(row.Drawn, 0, 999) || !between(row.Lost, 0, 999) ||
			!between(row.GoalsFor, 0, 9999) || !between(row.GoalsAgainst, 0, 9999) || !between(row.Points, -999, 9999) {
			return badRequest("A number in the table is out of range.")
		}
	}
	rows := b.Rows
	if rows == nil {
		rows = []manualRow{}
	}
	raw, _ := json.Marshal(rows)
	var out struct {
		Found bool `json:"found"`
		Saved int  `json:"saved"`
	}
	if err := dbJSON(sqlManualTable, &out, b.DivisionID, string(raw), updated); err != nil {
		logWarn("fixtures: manual table save failed: " + hostCode(err))
		return unavailable()
	}
	if !out.Found {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"saved": out.Saved})
}

type deductionBody struct {
	ID            int64  `json:"id"`
	Remove        bool   `json:"remove"`
	CompetitionID int64  `json:"competition_id"`
	SideID        int64  `json:"side_id"`
	Points        int    `json:"points"`
	Reason        string `json:"reason"`
}

// sqlAddDeduction adds a deduction when the side plays in the competition's season.
const sqlAddDeduction = `WITH i AS (INSERT INTO fx_deductions (competition_id, side_id, points, reason) ` +
	`SELECT c.id, s.id, $3::int, NULLIF($4::text, '') FROM fx_competitions c JOIN fx_sides s ON s.season_id = c.season_id ` +
	`WHERE c.id = $1::bigint AND s.id = $2::bigint RETURNING id) SELECT jsonb_build_object('id', id) FROM i`

const sqlRemoveDeduction = `DELETE FROM fx_deductions WHERE id = $1::bigint`

func saveDeduction(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b deductionBody
	if bad := adminBody(r, &b); bad != nil {
		return *bad
	}
	if b.Remove {
		if b.ID <= 0 {
			return badRequest("Pick a deduction.")
		}
		n, err := dbExecN(sqlRemoveDeduction, b.ID)
		if err != nil {
			logWarn("fixtures: deduction remove failed: " + hostCode(err))
			return unavailable()
		}
		if n == 0 {
			return notFound()
		}
		return jsonReply(http.StatusOK, map[string]any{"id": b.ID})
	}
	if b.ID != 0 || b.CompetitionID <= 0 || b.SideID <= 0 {
		return badRequest("Pick a competition and a side.")
	}
	if !between(b.Points, 1, 999) {
		return badRequest("Points go from 1 to 999.")
	}
	reason, ok := cleanText(b.Reason, maxReason)
	if !ok {
		return badRequest("The reason can be up to 200 characters.")
	}
	var out struct {
		ID int64 `json:"id"`
	}
	switch err := dbJSON(sqlAddDeduction, &out, b.CompetitionID, b.SideID, b.Points, reason); {
	case errors.Is(err, errNoRows):
		return badRequest("Pick a side of this competition's season.")
	case err != nil:
		logWarn("fixtures: deduction save failed: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"id": out.ID})
}
