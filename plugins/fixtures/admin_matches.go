package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	handle("GET /admin/matches", false, serveMatches)
	handle("POST /admin/matches", false, saveMatch)
}

const matchPageSize = 50

type sideRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// matchRow is one fixture in the list, kick-off in the plugin time zone.
type matchRow struct {
	ID            int64     `json:"id"`
	Kickoff       time.Time `json:"kickoff"`
	Home          sideRef   `json:"home"`
	Away          sideRef   `json:"away"`
	CompetitionID *int64    `json:"competition_id"`
	Competition   *string   `json:"competition"`
	DivisionID    *int64    `json:"division_id"`
	Division      *string   `json:"division"`
	Round         *int      `json:"round"`
	VenueID       *string   `json:"venue_id"`
	VenueText     *string   `json:"venue_text"`
	State         string    `json:"state"`
	StateReason   *string   `json:"state_reason"`
	Sync          string    `json:"sync"`
	SyncError     *string   `json:"sync_error"`
	EntityID      *string   `json:"entity_id"`
}

const sqlMatches = `SELECT jsonb_build_object('matches', (SELECT coalesce(jsonb_agg(q.x ORDER BY q.k, q.id), '[]'::jsonb) FROM (` +
	`SELECT m.kickoff AS k, m.id, jsonb_build_object('id', m.id, 'kickoff', m.kickoff, ` +
	`'home', jsonb_build_object('id', h.id, 'name', h.name), 'away', jsonb_build_object('id', a.id, 'name', a.name), ` +
	`'competition_id', m.competition_id, 'competition', c.name, 'division_id', m.division_id, 'division', d.name, ` +
	`'round', m.round, 'venue_id', m.venue_entity_id, 'venue_text', m.venue_text, 'state', m.state, ` +
	`'state_reason', m.state_reason, 'sync', m.sync, 'sync_error', m.sync_error, 'entity_id', m.entity_id) AS x ` +
	`FROM fx_matches m JOIN fx_sides h ON h.id = m.home_side_id JOIN fx_sides a ON a.id = m.away_side_id ` +
	`LEFT JOIN fx_competitions c ON c.id = m.competition_id LEFT JOIN fx_divisions d ON d.id = m.division_id ` +
	`WHERE m.season_id = $1 AND ($2::bigint IS NULL OR m.competition_id = $2::bigint) ` +
	`AND ($3::bigint IS NULL OR m.division_id = $3::bigint) ` +
	`ORDER BY m.kickoff, m.id LIMIT 51 OFFSET $4) q), ` +
	`'pending', (SELECT count(*) FROM fx_matches WHERE sync IN ('create','update','delete')))`

func serveMatches(r sdk.HTTPRequest) sdk.HTTPResponse {
	season, ok := queryID(r, "season")
	if !ok {
		return badRequest("Pick a season.")
	}
	var competition, division any
	if v := first(r.Query["competition"]); v != "" {
		if id, ok := parseID(v); ok {
			competition = id
		} else {
			return badRequest("Bad request.")
		}
	}
	if v := first(r.Query["division"]); v != "" {
		if id, ok := parseID(v); ok {
			division = id
		} else {
			return badRequest("Bad request.")
		}
	}
	page := int64(1)
	if v := first(r.Query["page"]); v != "" {
		if page, ok = parseID(v); !ok || page > 10000 {
			return badRequest("Bad request.")
		}
	}
	var res struct {
		Matches []matchRow `json:"matches"`
		Pending int        `json:"pending"`
	}
	if err := dbJSON(sqlMatches, &res, season, competition, division, (page-1)*matchPageSize); err != nil {
		logWarn("fixtures: matches query failed: " + hostCode(err))
		return unavailable()
	}
	loc, tz := siteLocation(loadSettings())
	out := map[string]any{"pending": res.Pending, "timezone": tz, "next_page": nil}
	if len(res.Matches) > matchPageSize {
		res.Matches = res.Matches[:matchPageSize]
		out["next_page"] = page + 1
	}
	for i := range res.Matches {
		res.Matches[i].Kickoff = res.Matches[i].Kickoff.In(loc)
	}
	if res.Matches == nil {
		res.Matches = []matchRow{}
	}
	out["matches"] = res.Matches
	return jsonReply(http.StatusOK, out)
}

type matchBody struct {
	ID            int64  `json:"id"`
	SeasonID      int64  `json:"season_id"`
	CompetitionID int64  `json:"competition_id"`
	DivisionID    int64  `json:"division_id"`
	Round         int    `json:"round"`
	HomeSideID    int64  `json:"home_side_id"`
	AwaySideID    int64  `json:"away_side_id"`
	Date          string `json:"date"`
	Time          string `json:"time"`
	VenueID       string `json:"venue_id"`
	VenueText     string `json:"venue_text"`
	State         string `json:"state"`
	StateReason   string `json:"state_reason"`
}

const sqlMatchCheck = `SELECT jsonb_build_object(` +
	`'season', EXISTS (SELECT 1 FROM fx_seasons WHERE id = $1 AND NOT deleting), ` +
	`'home', (SELECT name FROM fx_sides WHERE id = $2 AND season_id = $1), ` +
	`'away', (SELECT name FROM fx_sides WHERE id = $3 AND season_id = $1), ` +
	`'competition', ($4::bigint IS NULL OR EXISTS (SELECT 1 FROM fx_competitions WHERE id = $4::bigint AND season_id = $1)), ` +
	`'division', ($5::bigint IS NULL OR EXISTS (SELECT 1 FROM fx_divisions d JOIN fx_competitions c ON c.id = d.competition_id ` +
	`WHERE d.id = $5::bigint AND c.season_id = $1)))`

const (
	sqlMatchInsert = `INSERT INTO fx_matches (season_id, competition_id, division_id, round, home_side_id, away_side_id, ` +
		`kickoff, venue_entity_id, venue_slug, venue_text, state, state_reason, slug) ` +
		`VALUES ($1, $2::bigint, $3::bigint, $4::int, $5, $6, $7::timestamptz, $8, $9, $10, $11, $12, $13) ` +
		`RETURNING jsonb_build_object('id', id)`
	// The slug column is create-only, as in core: an edit never touches it.
	sqlMatchUpdate = `UPDATE fx_matches SET competition_id = $3::bigint, division_id = $4::bigint, round = $5::int, ` +
		`home_side_id = $6, away_side_id = $7, kickoff = $8::timestamptz, venue_entity_id = $9, venue_slug = $10, ` +
		`venue_text = $11, ` +
		`state = CASE WHEN result_id IS NOT NULL THEN 'played' ELSE $12 END, ` +
		`state_reason = CASE WHEN result_id IS NOT NULL THEN NULL ELSE $13 END, version = version + 1, ` +
		`sync = CASE WHEN sync IN ('create','error') AND entity_id IS NULL THEN 'create' ELSE 'update' END, ` +
		`attempts = 0, sync_error = NULL, updated_at = now() ` +
		`WHERE id = $1 AND season_id = $2 AND sync <> 'delete'`
	// sqlMatchTaken finds another match in the same slot. The unique index
	// cannot see a match without a competition, so this runs before the write.
	sqlMatchTaken = `SELECT jsonb_build_object('taken', EXISTS (SELECT 1 FROM fx_matches WHERE season_id = $1 ` +
		`AND competition_id IS NOT DISTINCT FROM $2::bigint AND home_side_id = $3 AND away_side_id = $4 ` +
		`AND kickoff = $5::timestamptz AND id <> $6))`
	sqlMatchSync = `SELECT jsonb_build_object('sync', (SELECT sync FROM fx_matches WHERE id = $1), ` +
		`'pending', (SELECT count(*) FROM fx_matches WHERE sync IN ('create','update','delete')))`
)

const slotTaken = "A match for these sides at this date and time already exists in this competition."

// isUniqueViolation reports whether a host error is a unique-index violation
// (SQLSTATE 23505), by code or by the text the host passes through.
func isUniqueViolation(err error) bool {
	var he *sdk.HostError
	if !errors.As(err, &he) {
		return false
	}
	c := strings.ToLower(he.Code + " " + he.Message)
	return strings.Contains(c, "23505") || strings.Contains(c, "unique") || strings.Contains(c, "duplicate key")
}

func positiveOrNil(n int64) any {
	if n > 0 {
		return n
	}
	return nil
}

// saveMatch adds a fixture, or replaces the fields of the one in "id". Either
// way only the row changes; the entry is written by the inline batch (or the
// next poll / cron when the host limiter says wait).
func saveMatch(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b matchBody
	if bad := adminBody(r, &b); bad != nil {
		return *bad
	}
	if b.ID < 0 || b.SeasonID <= 0 || b.CompetitionID < 0 || b.DivisionID < 0 || b.HomeSideID <= 0 || b.AwaySideID <= 0 {
		return badRequest("Pick a season and two sides.")
	}
	if b.HomeSideID == b.AwaySideID {
		return badRequest("Pick two different sides.")
	}
	if b.Round < 0 || b.Round > 999 {
		return badRequest("The round is a number from 1 to 999.")
	}
	state := orDefault(b.State, "scheduled")
	if state != "scheduled" && state != "postponed" {
		return badRequest("A fixture is scheduled or postponed.")
	}
	reason, ok := cleanText(b.StateReason, 200)
	if !ok {
		return badRequest("The reason can be up to 200 characters.")
	}
	venueText, ok := cleanText(b.VenueText, 200)
	if !ok {
		return badRequest("The venue text can be up to 200 characters.")
	}
	if strings.TrimSpace(b.Date) != b.Date || strings.TrimSpace(b.Time) != b.Time {
		return badRequest("Give the date as 2026-08-15 and the time as 14:00.")
	}
	loc, _ := siteLocation(loadSettings())
	kickoff, err := time.ParseInLocation("2006-01-02 15:04", b.Date+" "+b.Time, loc)
	if err != nil {
		return badRequest("Give the date as 2026-08-15 and the time as 14:00.")
	}
	venue, ok, err := resolveKit(b.VenueID, "venue")
	if err == nil && !ok {
		return badRequest("Pick a venue entry.")
	}
	if err != nil {
		logWarn("fixtures: entry lookup failed: " + hostCode(err))
		return unavailable()
	}
	if venueText == "" {
		venueText = venue.Name
	}
	var check struct {
		Season      bool    `json:"season"`
		Home        *string `json:"home"`
		Away        *string `json:"away"`
		Competition bool    `json:"competition"`
		Division    bool    `json:"division"`
	}
	if err := dbJSON(sqlMatchCheck, &check, b.SeasonID, b.HomeSideID, b.AwaySideID,
		positiveOrNil(b.CompetitionID), positiveOrNil(b.DivisionID)); err != nil {
		logWarn("fixtures: match check failed: " + hostCode(err))
		return unavailable()
	}
	switch {
	case !check.Season:
		return notFound()
	case check.Home == nil || check.Away == nil:
		return badRequest("Pick sides of this season.")
	case !check.Competition:
		return badRequest("Pick a competition of this season.")
	case !check.Division:
		return badRequest("Pick a division of this season.")
	}
	fields := []any{positiveOrNil(b.CompetitionID), positiveOrNil(b.DivisionID), positiveOrNil(int64(b.Round)),
		b.HomeSideID, b.AwaySideID, timeArg(kickoff),
		nilIfEmpty(venue.ID), nilIfEmpty(venue.Slug), nilIfEmpty(venueText), state, nilIfEmpty(reason)}
	id := b.ID
	var taken struct {
		Taken bool `json:"taken"`
	}
	if err := dbJSON(sqlMatchTaken, &taken, b.SeasonID, positiveOrNil(b.CompetitionID), b.HomeSideID, b.AwaySideID,
		timeArg(kickoff), id); err != nil {
		logWarn("fixtures: match slot check failed: " + hostCode(err))
		return unavailable()
	}
	if taken.Taken {
		return failReply(http.StatusConflict, slotTaken)
	}
	if id == 0 {
		var out struct {
			ID int64 `json:"id"`
		}
		slug := matchSlug(matchView{HomeName: *check.Home, AwayName: *check.Away, Kickoff: kickoff}, loc)
		args := append([]any{b.SeasonID}, fields...)
		args = append(args, slug)
		if err := dbJSON(sqlMatchInsert, &out, args...); err != nil {
			if isUniqueViolation(err) {
				return failReply(http.StatusConflict, slotTaken)
			}
			logWarn("fixtures: match insert failed: " + hostCode(err))
			return unavailable()
		}
		id = out.ID
	} else {
		n, err := dbExecN(sqlMatchUpdate, append([]any{id, b.SeasonID}, fields...)...)
		if err != nil {
			if isUniqueViolation(err) {
				return failReply(http.StatusConflict, slotTaken)
			}
			logWarn("fixtures: match update failed: " + hostCode(err))
			return unavailable()
		}
		if n == 0 {
			return notFound()
		}
	}
	runInlineSync(loc)
	return matchSyncReply(id)
}

// runInlineSync drains up to batchMax rows. It never fails the request: what
// is left stays pending for the poll and the cron.
func runInlineSync(loc *time.Location) {
	if _, err := syncBatch(sqlStore{}, hostEntities{}, loc, time.Now); err != nil {
		logWarn("fixtures: sync failed: " + hostCode(err))
	}
}

func matchSyncReply(id int64) sdk.HTTPResponse {
	var st struct {
		Sync    *string `json:"sync"`
		Pending int     `json:"pending"`
	}
	if err := dbJSON(sqlMatchSync, &st, id); err != nil {
		logWarn("fixtures: match state query failed: " + hostCode(err))
		return jsonReply(http.StatusOK, map[string]any{"id": id})
	}
	return jsonReply(http.StatusOK, map[string]any{"id": id, "sync": st.Sync, "pending": st.Pending})
}
