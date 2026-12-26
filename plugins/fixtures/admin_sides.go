package main

import (
	"errors"
	"net/http"
	"net/mail"

	"hatamoto.dev/sdk"
)

func init() {
	handle("GET /admin/sides", false, serveSides)
	handle("POST /admin/sides", false, saveSide)
}

const (
	entityListLimit = 200
	entityListPages = 5
)

// kitEntry is a team or venue entry as the side form picks it.
type kitEntry struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	SchemaSlug string `json:"schema_slug,omitempty"`
}

// listKit reads the entries of a kit schema, at most entityListPages pages.
// The kit may not be installed, so any host error gives an empty list.
func listKit(schema string) []kitEntry {
	all := []kitEntry{}
	cursor := ""
	for range entityListPages {
		args := map[string]any{"schema_slug": schema, "limit": entityListLimit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []kitEntry `json:"items"`
			NextCursor *string    `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			logWarn("fixtures: " + schema + " list failed: " + hostCode(err))
			return []kitEntry{}
		}
		all = append(all, res.Items...)
		if res.NextCursor == nil || *res.NextCursor == "" {
			break
		}
		cursor = *res.NextCursor
	}
	return all
}

const sqlSides = `SELECT jsonb_build_object('sides', coalesce(jsonb_agg(jsonb_build_object(` +
	`'id', s.id, 'name', s.name, 'division_id', s.division_id, ` +
	`'team', CASE WHEN s.team_entity_id IS NULL THEN NULL ELSE jsonb_build_object('id', s.team_entity_id, 'slug', s.team_slug, 'name', s.team_name) END, ` +
	`'venue', CASE WHEN s.venue_entity_id IS NULL THEN NULL ELSE jsonb_build_object('id', s.venue_entity_id, 'slug', s.venue_slug, 'name', s.venue_name) END, ` +
	`'manager_name', coalesce(s.manager_name, ''), 'manager_email', coalesce(s.manager_email, ''), ` +
	`'matches', (SELECT count(*) FROM fx_matches m WHERE m.home_side_id = s.id OR m.away_side_id = s.id)) ORDER BY s.name, s.id), '[]'::jsonb)) ` +
	`FROM fx_sides s WHERE s.season_id = $1`

func serveSides(r sdk.HTTPRequest) sdk.HTTPResponse {
	season, ok := queryID(r, "season")
	if !ok {
		return badRequest("Pick a season.")
	}
	var out map[string]any
	if err := dbJSON(sqlSides, &out, season); err != nil {
		logWarn("fixtures: sides query failed: " + hostCode(err))
		return unavailable()
	}
	out["teams"] = listKit("team")
	out["venues"] = listKit("venue")
	return jsonReply(http.StatusOK, out)
}

type sideBody struct {
	ID           int64  `json:"id"`
	SeasonID     int64  `json:"season_id"`
	DivisionID   int64  `json:"division_id"`
	Name         string `json:"name"`
	TeamID       string `json:"team_id"`
	VenueID      string `json:"venue_id"`
	ManagerName  string `json:"manager_name"`
	ManagerEmail string `json:"manager_email"`
}

// resolveKit looks up the team or venue entry id names. ok is false when the
// id is not an entry of that schema; err is a host failure.
func resolveKit(id, schema string) (e kitEntry, ok bool, err error) {
	if id == "" {
		return kitEntry{}, true, nil
	}
	if len(id) > 64 {
		return kitEntry{}, false, nil
	}
	err = callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e)
	var he *sdk.HostError
	if errors.As(err, &he) && (he.Code == sdk.ErrNotFound || he.Code == sdk.ErrInvalidArgument) {
		return kitEntry{}, false, nil
	}
	if err != nil {
		return kitEntry{}, false, err
	}
	return e, e.SchemaSlug == schema, nil
}

func validEmail(s string) bool {
	if s == "" {
		return true
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254
}

const sqlSideCheck = `SELECT jsonb_build_object(` +
	`'season', EXISTS (SELECT 1 FROM fx_seasons WHERE id = $1 AND NOT deleting), ` +
	`'division', ($2::bigint IS NULL OR EXISTS (SELECT 1 FROM fx_divisions d JOIN fx_competitions c ON c.id = d.competition_id ` +
	`WHERE d.id = $2::bigint AND c.season_id = $1)), ` +
	`'dup', EXISTS (SELECT 1 FROM fx_sides WHERE season_id = $1 AND name = $3 AND id <> $4::bigint))`

const (
	sqlSideInsert = `INSERT INTO fx_sides (season_id, division_id, name, team_entity_id, team_slug, team_name, ` +
		`venue_entity_id, venue_slug, venue_name, manager_name, manager_email) ` +
		`VALUES ($1, $2::bigint, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING jsonb_build_object('id', id)`
	sqlSideUpdate = `UPDATE fx_sides SET division_id = $3::bigint, name = $4, team_entity_id = $5, team_slug = $6, team_name = $7, ` +
		`venue_entity_id = $8, venue_slug = $9, venue_name = $10, manager_name = $11, manager_email = $12 ` +
		`WHERE id = $1 AND season_id = $2`
)

// nilIfEmpty sends "" as SQL NULL.
func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// saveSide adds a side to a season, or replaces the fields of the one in "id".
// Empty optional fields clear what was stored.
func saveSide(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b sideBody
	if bad := adminBody(r, &b); bad != nil {
		return *bad
	}
	name, ok := cleanText(b.Name, 80)
	if !ok || name == "" {
		return badRequest("Give the side a name of up to 80 characters.")
	}
	mgr, ok := cleanText(b.ManagerName, 120)
	if !ok {
		return badRequest("The manager name can be up to 120 characters.")
	}
	email, ok := cleanText(b.ManagerEmail, 254)
	if !ok || !validEmail(email) {
		return badRequest("That email address does not look right.")
	}
	if b.ID < 0 || b.SeasonID <= 0 || b.DivisionID < 0 {
		return badRequest("Pick a season.")
	}
	team, ok, err := resolveKit(b.TeamID, "team")
	if err == nil && !ok {
		return badRequest("Pick a team entry.")
	}
	var venue kitEntry
	if err == nil {
		if venue, ok, err = resolveKit(b.VenueID, "venue"); err == nil && !ok {
			return badRequest("Pick a venue entry.")
		}
	}
	if err != nil {
		logWarn("fixtures: entry lookup failed: " + hostCode(err))
		return unavailable()
	}
	var division any
	if b.DivisionID > 0 {
		division = b.DivisionID
	}
	var check struct {
		Season   bool `json:"season"`
		Division bool `json:"division"`
		Dup      bool `json:"dup"`
	}
	if err := dbJSON(sqlSideCheck, &check, b.SeasonID, division, name, b.ID); err != nil {
		logWarn("fixtures: side check failed: " + hostCode(err))
		return unavailable()
	}
	switch {
	case !check.Season:
		return notFound()
	case !check.Division:
		return badRequest("Pick a division of this season.")
	case check.Dup:
		return failReply(http.StatusConflict, "A side with that name exists in this season.")
	}
	fields := []any{nilIfEmpty(team.ID), nilIfEmpty(team.Slug), nilIfEmpty(team.Name),
		nilIfEmpty(venue.ID), nilIfEmpty(venue.Slug), nilIfEmpty(venue.Name), nilIfEmpty(mgr), nilIfEmpty(email)}
	if b.ID == 0 {
		var out struct {
			ID int64 `json:"id"`
		}
		args := append([]any{b.SeasonID, division, name}, fields...)
		if err := dbJSON(sqlSideInsert, &out, args...); err != nil {
			logWarn("fixtures: side insert failed: " + hostCode(err))
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"id": out.ID})
	}
	args := append([]any{b.ID, b.SeasonID, division, name}, fields...)
	n, err := dbExecN(sqlSideUpdate, args...)
	if err != nil {
		logWarn("fixtures: side update failed: " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"id": b.ID})
}
