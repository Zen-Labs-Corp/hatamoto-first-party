package main

import (
	"encoding/json"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	handle("POST /admin/generate/preview", false, previewGenerate)
	handle("POST /admin/generate", false, generateMatches)
}

type generateBody struct {
	SeasonID      int64  `json:"season_id"`
	CompetitionID int64  `json:"competition_id"`
	DivisionID    int64  `json:"division_id"`
	Format        string `json:"format"`
	FirstDate     string `json:"first_date"`
	Time          string `json:"time"`
	EveryDays     int    `json:"every_days"`
	VenueID       string `json:"venue_id"`
}

// sqlGenerateSides reads what a generate request needs in one go: that the
// division belongs to the competition and season, whether it already has
// matches, and its sides.
const sqlGenerateSides = `SELECT jsonb_build_object(` +
	`'found', EXISTS (SELECT 1 FROM fx_divisions d JOIN fx_competitions c ON c.id = d.competition_id ` +
	`JOIN fx_seasons s ON s.id = c.season_id WHERE d.id = $1 AND c.id = $3 AND s.id = $2 AND NOT s.deleting), ` +
	`'has_matches', EXISTS (SELECT 1 FROM fx_matches WHERE division_id = $1 AND competition_id = $3), ` +
	`'sides', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', s.id, 'name', s.name, ` +
	`'venue_id', coalesce(s.venue_entity_id, ''), 'venue_slug', coalesce(s.venue_slug, ''), ` +
	`'venue_name', coalesce(s.venue_name, '')) ORDER BY s.name, s.id), '[]'::jsonb) ` +
	`FROM fx_sides s WHERE s.division_id = $1 AND s.season_id = $2))`

// sqlGenerate adds the job and its matches in one statement, so a failure
// leaves neither. The job row only appears while the division has no matches,
// and the matches follow the job, so a second request finds nothing to write.
// Slots already taken (say by a manual match without a division) are left out,
// and ON CONFLICT covers a request racing this one: one clash never aborts the
// batch, and the reply counts only the rows inserted.
const sqlGenerate = `WITH x AS (SELECT r.* FROM jsonb_to_recordset($4::jsonb) AS r(round int, home bigint, away bigint, ` +
	`kickoff timestamptz, venue_id text, venue_slug text, venue_text text, slug text) ` +
	`WHERE NOT EXISTS (SELECT 1 FROM fx_matches m WHERE m.season_id = $1::bigint AND m.competition_id = $2::bigint ` +
	`AND m.home_side_id = r.home AND m.away_side_id = r.away AND m.kickoff = r.kickoff)), ` +
	`j AS (INSERT INTO fx_jobs (kind, season_id, total, created_by) ` +
	`SELECT 'generate', $1::bigint, (SELECT count(*) FROM x)::int, $5::text WHERE EXISTS (SELECT 1 FROM x) AND NOT EXISTS ` +
	`(SELECT 1 FROM fx_matches WHERE division_id = $3::bigint AND competition_id = $2::bigint) RETURNING id, total), ` +
	`ins AS (INSERT INTO fx_matches (season_id, competition_id, division_id, round, home_side_id, away_side_id, ` +
	`kickoff, venue_entity_id, venue_slug, venue_text, state, slug, sync, job_id) ` +
	`SELECT $1::bigint, $2::bigint, $3::bigint, x.round, x.home, x.away, x.kickoff, x.venue_id, x.venue_slug, x.venue_text, ` +
	`'scheduled', x.slug, 'create', j.id FROM j, x ` +
	`ON CONFLICT (season_id, competition_id, home_side_id, away_side_id, kickoff) DO NOTHING RETURNING id) ` +
	`SELECT jsonb_build_object('job_id', (SELECT id FROM j), 'total', (SELECT total FROM j), ` +
	`'matches', (SELECT count(*) FROM ins))`

type genLoad struct {
	Found      bool `json:"found"`
	HasMatches bool `json:"has_matches"`
	Sides      []struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		VenueID   string `json:"venue_id"`
		VenueSlug string `json:"venue_slug"`
		VenueName string `json:"venue_name"`
	} `json:"sides"`
}

// planGenerate checks the request, loads the division and builds the rounds.
// A non-nil response is the refusal.
func planGenerate(r sdk.HTTPRequest) (b generateBody, load genLoad, rounds []genRound, loc *time.Location, refusal *sdk.HTTPResponse) {
	refuse := func(res sdk.HTTPResponse) (generateBody, genLoad, []genRound, *time.Location, *sdk.HTTPResponse) {
		return b, load, nil, nil, &res
	}
	if bad := adminBody(r, &b); bad != nil {
		return refuse(*bad)
	}
	if b.SeasonID <= 0 || b.CompetitionID <= 0 || b.DivisionID <= 0 {
		return refuse(badRequest("Pick a season, a competition and a division."))
	}
	if b.Format != "double" && b.Format != "single" {
		return refuse(badRequest("Pick home and away, or one meeting."))
	}
	venue, ok, err := resolveKit(b.VenueID, "venue")
	if err == nil && !ok {
		return refuse(badRequest("Pick a venue entry."))
	}
	if err != nil {
		logWarn("fixtures: entry lookup failed: " + hostCode(err))
		return refuse(unavailable())
	}
	if err := dbJSON(sqlGenerateSides, &load, b.DivisionID, b.SeasonID, b.CompetitionID); err != nil {
		logWarn("fixtures: generate load failed: " + hostCode(err))
		return refuse(unavailable())
	}
	if !load.Found {
		return refuse(notFound())
	}
	sides := make([]genSide, len(load.Sides))
	for i, s := range load.Sides {
		sides[i] = genSide{ID: s.ID, Name: s.Name, VenueEntityID: s.VenueID, VenueSlug: s.VenueSlug, VenueName: s.VenueName}
	}
	loc, _ = siteLocation(loadSettings())
	rounds, err = schedule(sides, genOptions{
		Double: b.Format == "double", FirstDate: b.FirstDate, Time: b.Time, EveryDays: b.EveryDays,
		DefaultVenueID: venue.ID, DefaultVenueSlug: venue.Slug, DefaultVenueName: venue.Name,
	}, loc)
	if err != nil {
		return refuse(badRequest(err.Error()))
	}
	return b, load, rounds, loc, nil
}

func countMatches(rounds []genRound) int {
	n := 0
	for _, rd := range rounds {
		n += len(rd.Matches)
	}
	return n
}

// previewGenerate shows what generate would write. It writes nothing.
func previewGenerate(r sdk.HTTPRequest) sdk.HTTPResponse {
	_, load, rounds, loc, refusal := planGenerate(r)
	if refusal != nil {
		return *refusal
	}
	type previewMatch struct {
		Kickoff string `json:"kickoff"`
		Home    string `json:"home"`
		Away    string `json:"away"`
		Venue   string `json:"venue"`
	}
	type previewRound struct {
		Round   int            `json:"round"`
		Date    string         `json:"date"`
		Matches []previewMatch `json:"matches"`
		Bye     string         `json:"bye"`
	}
	out := make([]previewRound, len(rounds))
	for i, rd := range rounds {
		out[i] = previewRound{Round: rd.Round, Date: rd.Date, Bye: rd.Bye, Matches: make([]previewMatch, len(rd.Matches))}
		for j, m := range rd.Matches {
			out[i].Matches[j] = previewMatch{m.Kickoff.In(loc).Format(time.RFC3339), m.Home.Name, m.Away.Name, m.VenueText}
		}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"sides": len(load.Sides), "matches": countMatches(rounds), "rounds": out, "has_matches": load.HasMatches,
	})
}

// generateMatches writes one match row per pairing and a job row, then drains
// one batch of entry writes. The rest is written by the job poll and the cron.
func generateMatches(r sdk.HTTPRequest) sdk.HTTPResponse {
	b, load, rounds, loc, refusal := planGenerate(r)
	if refusal != nil {
		return *refusal
	}
	const exists = "This division already has fixtures."
	if load.HasMatches {
		return failReply(http.StatusConflict, exists)
	}
	type record struct {
		Round     int    `json:"round"`
		Home      int64  `json:"home"`
		Away      int64  `json:"away"`
		Kickoff   string `json:"kickoff"`
		VenueID   any    `json:"venue_id"`
		VenueSlug any    `json:"venue_slug"`
		VenueText any    `json:"venue_text"`
		Slug      string `json:"slug"`
	}
	records := make([]record, 0, countMatches(rounds))
	for _, rd := range rounds {
		for _, m := range rd.Matches {
			slug := matchSlug(matchView{HomeName: m.Home.Name, AwayName: m.Away.Name, Kickoff: m.Kickoff}, loc)
			records = append(records, record{m.Round, m.Home.ID, m.Away.ID, timeArg(m.Kickoff),
				nilIfEmpty(m.VenueEntityID), nilIfEmpty(m.VenueSlug), nilIfEmpty(m.VenueText), slug})
		}
	}
	if len(records) == 0 {
		return badRequest("Add at least two sides to this division first.")
	}
	body, err := json.Marshal(records)
	if err != nil {
		return unavailable()
	}
	var res struct {
		JobID   *int64 `json:"job_id"`
		Total   int    `json:"total"`
		Matches int    `json:"matches"`
	}
	if err := dbJSON(sqlGenerate, &res, b.SeasonID, b.CompetitionID, b.DivisionID, string(body), r.User.ID); err != nil {
		logWarn("fixtures: generate failed: " + hostCode(err))
		return unavailable()
	}
	if res.JobID == nil {
		return failReply(http.StatusConflict, exists)
	}
	if res.Matches == 0 {
		dropEmptyJob(*res.JobID)
		return failReply(http.StatusConflict, exists)
	}
	fixJobTotal(*res.JobID, res.Total, res.Matches)
	runInlineSync(loc)
	return jsonReply(http.StatusOK, map[string]any{"job_id": *res.JobID, "matches": res.Matches})
}
