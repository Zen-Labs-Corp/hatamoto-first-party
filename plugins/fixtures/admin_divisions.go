package main

import (
	"errors"
	"net/http"

	"hatamoto.dev/sdk"
)

func init() {
	handle("GET /admin/divisions", false, serveDivisions)
	handle("POST /admin/divisions", false, saveDivision)
}

const sqlDivisions = `SELECT jsonb_build_object('divisions', coalesce(jsonb_agg(jsonb_build_object(` +
	`'id', d.id, 'name', d.name, 'sort', d.sort, ` +
	`'sides', (SELECT count(*) FROM fx_sides x WHERE x.division_id = d.id)) ORDER BY d.sort, d.id), '[]'::jsonb)) ` +
	`FROM fx_divisions d WHERE d.competition_id = $1`

func serveDivisions(r sdk.HTTPRequest) sdk.HTTPResponse {
	comp, ok := queryID(r, "competition")
	if !ok {
		return badRequest("Pick a competition.")
	}
	var out map[string]any
	if err := dbJSON(sqlDivisions, &out, comp); err != nil {
		logWarn("fixtures: divisions query failed: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, out)
}

type divisionBody struct {
	ID            int64  `json:"id"`
	CompetitionID int64  `json:"competition_id"`
	Name          string `json:"name"`
	Sort          *int   `json:"sort"`
}

const (
	sqlDivisionInsert = `INSERT INTO fx_divisions (competition_id, name, sort) ` +
		`SELECT c.id, $2, coalesce($3::int, 0) FROM fx_competitions c JOIN fx_seasons s ON s.id = c.season_id ` +
		`WHERE c.id = $1 AND NOT s.deleting RETURNING jsonb_build_object('id', id)`
	sqlDivisionUpdate = `UPDATE fx_divisions d SET name = $2, sort = coalesce($3::int, d.sort) WHERE d.id = $1 AND EXISTS (` +
		`SELECT 1 FROM fx_competitions c JOIN fx_seasons s ON s.id = c.season_id WHERE c.id = d.competition_id AND NOT s.deleting)`
)

// saveDivision adds a division to a competition, or edits the one in "id".
func saveDivision(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b divisionBody
	if bad := adminBody(r, &b); bad != nil {
		return *bad
	}
	name, ok := cleanText(b.Name, 80)
	if !ok || name == "" {
		return badRequest("Give the division a name of up to 80 characters.")
	}
	if b.Sort != nil && (*b.Sort < 0 || *b.Sort > 999) {
		return badRequest("Sort goes from 0 to 999.")
	}
	if b.ID < 0 || b.CompetitionID < 0 || (b.ID == 0 && b.CompetitionID == 0) {
		return badRequest("Pick a competition.")
	}
	if b.ID == 0 {
		var out struct {
			ID int64 `json:"id"`
		}
		err := dbJSON(sqlDivisionInsert, &out, b.CompetitionID, name, b.Sort)
		if errors.Is(err, errNoRows) {
			return notFound()
		}
		if err != nil {
			logWarn("fixtures: division insert failed: " + hostCode(err))
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"id": out.ID})
	}
	n, err := dbExecN(sqlDivisionUpdate, b.ID, name, b.Sort)
	if err != nil {
		logWarn("fixtures: division update failed: " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"id": b.ID})
}
