package main

import "hatamoto.dev/sdk"

// The hooks keep the cached team and venue names of the plugin tables in step
// with the kit entries. They touch the database only (no entry writes), ignore
// every other schema (the plugin's own `match` writes fire these too) and
// never return an error: a failed hook must not disturb the host.

const (
	sqlTeamSideUpdate = `UPDATE fx_sides SET team_slug = left($2, 255), team_name = left($3, 255) WHERE team_entity_id = $1`
	sqlTeamSideClear  = `UPDATE fx_sides SET team_entity_id = NULL, team_slug = NULL, team_name = NULL WHERE team_entity_id = $1`

	sqlVenueSideUpdate  = `UPDATE fx_sides SET venue_slug = left($2, 255), venue_name = left($3, 255) WHERE venue_entity_id = $1`
	sqlVenueMatchUpdate = `UPDATE fx_matches SET venue_slug = left($2, 255) WHERE venue_entity_id = $1`
	sqlVenueSideClear   = `UPDATE fx_sides SET venue_entity_id = NULL, venue_slug = NULL, venue_name = NULL WHERE venue_entity_id = $1`
	sqlVenueMatchClear  = `UPDATE fx_matches SET venue_entity_id = NULL, venue_slug = NULL WHERE venue_entity_id = $1`
)

func onEntityChanged(e sdk.EntityEvent) error {
	switch e.SchemaSlug {
	case "team":
		hookExec(e.SchemaSlug, sqlTeamSideUpdate, e.ID, e.Slug, e.Name)
	case "venue":
		hookExec(e.SchemaSlug, sqlVenueSideUpdate, e.ID, e.Slug, e.Name)
		hookExec(e.SchemaSlug, sqlVenueMatchUpdate, e.ID, e.Slug)
	}
	return nil
}

func onEntityDeleted(e sdk.EntityEvent) error {
	switch e.SchemaSlug {
	case "team":
		hookExec(e.SchemaSlug, sqlTeamSideClear, e.ID)
	case "venue":
		hookExec(e.SchemaSlug, sqlVenueSideClear, e.ID)
		hookExec(e.SchemaSlug, sqlVenueMatchClear, e.ID)
	}
	return nil
}

// hookExec runs one statement and logs a failure by schema and host code, never
// by entry name.
func hookExec(schema, sql string, args ...any) {
	if err := dbExec(sql, args...); err != nil {
		logWarn("fixtures: " + schema + " hook failed: " + hostCode(err))
	}
}
