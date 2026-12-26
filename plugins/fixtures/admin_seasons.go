package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	handle("GET /admin/seasons", false, serveSeasons)
	handle("POST /admin/seasons", false, saveSeason)
}

const dateLayout = "2006-01-02"

const sqlSeasons = `SELECT jsonb_build_object('seasons', coalesce(jsonb_agg(jsonb_build_object(` +
	`'id', s.id, 'name', s.name, 'starts_on', s.starts_on, 'ends_on', s.ends_on, 'deleting', s.deleting, ` +
	`'matches', (SELECT count(*) FROM fx_matches m WHERE m.season_id = s.id)) ORDER BY s.id DESC), '[]'::jsonb)) ` +
	`FROM fx_seasons s`

func serveSeasons(sdk.HTTPRequest) sdk.HTTPResponse {
	var out map[string]any
	if err := dbJSON(sqlSeasons, &out); err != nil {
		logWarn("fixtures: seasons query failed: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, out)
}

type seasonBody struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	StartsOn string `json:"starts_on"`
	EndsOn   string `json:"ends_on"`
}

// optDate parses an optional YYYY-MM-DD date; "" is no date (nil).
func optDate(s string) (any, time.Time, bool) {
	if s == "" {
		return nil, time.Time{}, true
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return nil, time.Time{}, false
	}
	return s, t, true
}

const (
	sqlSeasonInsert = `INSERT INTO fx_seasons (name, starts_on, ends_on) VALUES ($1, $2::date, $3::date) ` +
		`RETURNING jsonb_build_object('id', id)`
	sqlSeasonUpdate = `UPDATE fx_seasons SET name = $2, starts_on = $3::date, ends_on = $4::date ` +
		`WHERE id = $1 AND NOT deleting`
)

// saveSeason adds a season, or renames and re-dates the one in "id".
func saveSeason(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b seasonBody
	if bad := adminBody(r, &b); bad != nil {
		return *bad
	}
	name, ok := cleanText(b.Name, 80)
	if !ok || name == "" {
		return badRequest("Give the season a name of up to 80 characters.")
	}
	starts, st, ok1 := optDate(b.StartsOn)
	ends, en, ok2 := optDate(b.EndsOn)
	if !ok1 || !ok2 {
		return badRequest("Dates look like 2026-08-15.")
	}
	if starts != nil && ends != nil && en.Before(st) {
		return badRequest("The season cannot end before it starts.")
	}
	if b.ID < 0 {
		return badRequest("Bad request.")
	}
	if b.ID == 0 {
		var out struct {
			ID int64 `json:"id"`
		}
		if err := dbJSON(sqlSeasonInsert, &out, name, starts, ends); err != nil {
			logWarn("fixtures: season insert failed: " + hostCode(err))
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"id": out.ID})
	}
	n, err := dbExecN(sqlSeasonUpdate, b.ID, name, starts, ends)
	if err != nil {
		logWarn("fixtures: season update failed: " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"id": b.ID})
}
