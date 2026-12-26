package main

import (
	"encoding/json"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

const sqlImportSides = `WITH ins AS (INSERT INTO fx_sides (season_id, division_id, name, team_entity_id, team_slug, team_name, ` +
	`manager_name, manager_email) ` +
	`SELECT $1::bigint, x.division_id, x.name, x.team_id, x.team_slug, x.team_name, x.manager_name, x.manager_email ` +
	`FROM jsonb_to_recordset($2::jsonb) AS x(name text, division_id bigint, team_id text, team_slug text, team_name text, ` +
	`manager_name text, manager_email text) ON CONFLICT (season_id, name) DO NOTHING RETURNING id) ` +
	`SELECT jsonb_build_object('created', (SELECT count(*) FROM ins))`

// sqlImportFixtures skips fixtures already in the season (same competition,
// sides and kickoff) and repeats inside the file, so a second commit writes
// nothing. ON CONFLICT covers a commit racing this one, and the reply counts
// only the rows inserted.
const sqlImportFixtures = `WITH x AS (SELECT DISTINCT ON (r.competition_id, r.home, r.away, r.kickoff) r.* ` +
	`FROM jsonb_to_recordset($2::jsonb) AS r(competition_id bigint, division_id bigint, round int, home bigint, ` +
	`away bigint, kickoff timestamptz, venue_id text, venue_slug text, venue_text text, slug text) ` +
	`WHERE NOT EXISTS (SELECT 1 FROM fx_matches m WHERE m.season_id = $1::bigint AND m.home_side_id = r.home ` +
	`AND m.away_side_id = r.away AND m.kickoff = r.kickoff AND m.competition_id IS NOT DISTINCT FROM r.competition_id) ` +
	`ORDER BY r.competition_id, r.home, r.away, r.kickoff), ` +
	`j AS (INSERT INTO fx_jobs (kind, season_id, total, created_by) ` +
	`SELECT 'import', $1::bigint, (SELECT count(*) FROM x)::int, $3::text WHERE EXISTS (SELECT 1 FROM x) RETURNING id, total), ` +
	`ins AS (INSERT INTO fx_matches (season_id, competition_id, division_id, round, home_side_id, away_side_id, ` +
	`kickoff, venue_entity_id, venue_slug, venue_text, state, slug, sync, job_id) ` +
	`SELECT $1::bigint, x.competition_id, x.division_id, x.round, x.home, x.away, x.kickoff, x.venue_id, x.venue_slug, ` +
	`x.venue_text, 'scheduled', x.slug, 'create', j.id FROM j, x ` +
	`ON CONFLICT (season_id, competition_id, home_side_id, away_side_id, kickoff) DO NOTHING RETURNING id) ` +
	`SELECT jsonb_build_object('job_id', (SELECT id FROM j), 'total', (SELECT total FROM j), 'created', (SELECT count(*) FROM ins))`

// serveCommit checks the file again and writes the valid rows; the rest come
// back as errors. Sides are written at once; fixtures are rows plus a job, and
// one batch of entries is written inline.
func serveCommit(r sdk.HTTPRequest) sdk.HTTPResponse {
	b, rows, loc, refusal := prepareImport(r)
	if refusal != nil {
		return *refusal
	}
	if b.Kind == "sides" {
		return commitSides(b, rows)
	}
	return commitFixtures(b, rows, loc, r.User.ID)
}

func commitSides(b importBody, rows []rowCheck) sdk.HTTPResponse {
	type record struct {
		Name         string `json:"name"`
		DivisionID   any    `json:"division_id"`
		TeamID       any    `json:"team_id"`
		TeamSlug     any    `json:"team_slug"`
		TeamName     any    `json:"team_name"`
		ManagerName  any    `json:"manager_name"`
		ManagerEmail any    `json:"manager_email"`
	}
	var records []record
	valid := 0
	for _, row := range rows {
		if len(row.Errors) > 0 {
			continue
		}
		valid++
		if s := row.Side; !s.Exists {
			records = append(records, record{s.Name, positiveOrNil(s.DivisionID), nilIfEmpty(s.TeamID),
				nilIfEmpty(s.TeamSlug), nilIfEmpty(s.TeamName), nilIfEmpty(s.ManagerName), nilIfEmpty(s.ManagerEmail)})
		}
	}
	created := 0
	if len(records) > 0 {
		body, _ := json.Marshal(records)
		var res struct {
			Created int `json:"created"`
		}
		if err := dbJSON(sqlImportSides, &res, b.SeasonID, string(body)); err != nil {
			logWarn("fixtures: side import failed: " + hostCode(err))
			return unavailable()
		}
		created = res.Created
	}
	return jsonReply(http.StatusOK, map[string]any{"created": created, "skipped": valid - created, "errors": errorRows(rows)})
}

func commitFixtures(b importBody, rows []rowCheck, loc *time.Location, userID string) sdk.HTTPResponse {
	type record struct {
		CompetitionID any    `json:"competition_id"`
		DivisionID    any    `json:"division_id"`
		Round         any    `json:"round"`
		Home          int64  `json:"home"`
		Away          int64  `json:"away"`
		Kickoff       string `json:"kickoff"`
		VenueID       any    `json:"venue_id"`
		VenueSlug     any    `json:"venue_slug"`
		VenueText     any    `json:"venue_text"`
		Slug          string `json:"slug"`
	}
	var records []record
	for _, row := range rows {
		if len(row.Errors) > 0 {
			continue
		}
		f := row.Fixture
		slug := matchSlug(matchView{HomeName: f.HomeName, AwayName: f.AwayName, Kickoff: f.Kickoff}, loc)
		records = append(records, record{positiveOrNil(f.CompetitionID), positiveOrNil(f.DivisionID), positiveOrNil(int64(f.Round)),
			f.HomeID, f.AwayID, timeArg(f.Kickoff), nilIfEmpty(f.VenueEntityID), nilIfEmpty(f.VenueSlug), nilIfEmpty(f.VenueText), slug})
	}
	out := map[string]any{"job_id": nil, "created": 0, "skipped": 0, "errors": errorRows(rows)}
	if len(records) == 0 {
		return jsonReply(http.StatusOK, out)
	}
	body, _ := json.Marshal(records)
	var res struct {
		JobID   *int64 `json:"job_id"`
		Total   int    `json:"total"`
		Created int    `json:"created"`
	}
	if err := dbJSON(sqlImportFixtures, &res, b.SeasonID, string(body), userID); err != nil {
		logWarn("fixtures: fixture import failed: " + hostCode(err))
		return unavailable()
	}
	if res.JobID != nil {
		if res.Created == 0 {
			dropEmptyJob(*res.JobID)
			res.JobID = nil
		} else {
			fixJobTotal(*res.JobID, res.Total, res.Created)
			runInlineSync(loc)
		}
	}
	out["job_id"], out["created"], out["skipped"] = res.JobID, res.Created, len(records)-res.Created
	return jsonReply(http.StatusOK, out)
}
