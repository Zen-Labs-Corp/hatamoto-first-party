package main

import (
	"regexp"
	"strconv"
	"time"
)

// The public read model: one query per view, shared by the pages, the funcs,
// the calendar feeds and the JSON-LD. Nothing here writes.

var now = time.Now

const (
	pageSize     = 20
	maxPage      = 500
	windowDays   = 14
	maxFuncIndex = 10
)

// Row selection modes.
const (
	modeFixtures  = "fixtures"  // every match not played yet, off ones included
	modeScheduled = "scheduled" // only matches that will be played
	modeResults   = "results"   // played matches
	modeAny       = "any"       // every state
)

var (
	teamSlugRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)
	matchSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,119}$`)
)

type pubSide struct {
	Name     string `json:"name"`
	TeamSlug string `json:"team_slug"` // "" for an opponent
}

type pubMatch struct {
	EntityID      string    `json:"entity_id"`
	Slug          string    `json:"slug"`
	Kickoff       time.Time `json:"kickoff"`
	State         string    `json:"state"`
	Version       int64     `json:"version"`
	Home          pubSide   `json:"home"`
	Away          pubSide   `json:"away"`
	CompetitionID int64     `json:"competition_id"`
	Competition   string    `json:"competition"`
	Round         int       `json:"round"`
	VenueEntityID string    `json:"venue_entity_id"`
	VenueSlug     string    `json:"venue_slug"`
	VenueText     string    `json:"venue_text"`
	VenueName     string    `json:"venue_name"` // the home side's venue name
	HomeScore     *int      `json:"home_score"`
	AwayScore     *int      `json:"away_score"`
	ScoreText     string    `json:"score_text"`
	Pending       bool      `json:"pending"` // the entry still waits for a write
}

// matchFilter selects rows. From is inclusive and To exclusive; a zero time is
// open. Pair, when set, keeps the matches between two side names in any order.
type matchFilter struct {
	Team        string
	Competition int64
	Season      int64
	Venue       string // "home", "away" or ""
	Page        int
	Mode        string
	From, To    time.Time
	Desc        bool
	Limit       int
	Offset      int
	Slug        string
	Pair        [2]string
	Ours        bool // only matches with a side that has a team entry
	EntityID    string
}

// parseFilter reads the page query. A value that is not valid is ignored,
// never kept: the result is only ever used as a SQL argument or to build links
// from its own fields.
func parseFilter(q map[string]string) matchFilter {
	var f matchFilter
	if v := q["team"]; teamSlugRe.MatchString(v) {
		f.Team = v
	}
	f.Competition = positiveInt(q["competition"])
	f.Season = positiveInt(q["season"])
	if v := q["venue"]; v == "home" || v == "away" {
		f.Venue = v
	}
	if p := positiveInt(q["page"]); p > 1 && p <= maxPage {
		f.Page = int(p)
	}
	return f
}

// positiveInt parses a decimal id; anything else is 0.
func positiveInt(s string) int64 {
	if len(s) == 0 || len(s) > 12 {
		return 0
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// narrowed reports a filter the visitor chose.
func (f matchFilter) narrowed() bool {
	return f.Team != "" || f.Competition != 0 || f.Season != 0 || f.Venue != ""
}

// pageWindow applies the view defaults for a list page: without a chosen
// filter, 14 days from today (fixtures) or back from today (results), counted
// in the site zone; with one, the whole future or past. Rows are paged.
func pageWindow(f matchFilter, mode string, at time.Time, loc *time.Location) matchFilter {
	f.Mode = mode
	f.Limit = pageSize
	if f.Page > 1 {
		f.Offset = (f.Page - 1) * pageSize
	}
	t := at.In(loc)
	today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	if mode == modeResults {
		f.Desc = true
		f.To = today.AddDate(0, 0, 1)
		if !f.narrowed() {
			f.From = today.AddDate(0, 0, -windowDays)
		}
		return f
	}
	f.From = today
	if !f.narrowed() {
		f.To = today.AddDate(0, 0, windowDays+1)
	}
	return f
}

// matchSQL has one row source and ten arguments, in this order:
// team, competition, season, venue, from, to, mode, desc, limit, offset;
// then slug, name a, name b, ours, entry id. Ours means a side with a team entry.
const matchSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(x) - 'rn' ORDER BY x.rn), '[]'::jsonb) FROM (` +
	`SELECT row_number() OVER (ORDER BY CASE WHEN $8::boolean THEN -extract(epoch FROM m.kickoff) ELSE extract(epoch FROM m.kickoff) END, m.id) AS rn, ` +
	`m.entity_id, m.slug, m.kickoff, m.state, m.version::bigint AS version, ` +
	`jsonb_build_object('name', h.name, 'team_slug', COALESCE(h.team_slug, '')) AS home, ` +
	`jsonb_build_object('name', a.name, 'team_slug', COALESCE(a.team_slug, '')) AS away, ` +
	`COALESCE(m.competition_id, 0) AS competition_id, COALESCE(c.name, '') AS competition, COALESCE(m.round, 0) AS round, ` +
	`COALESCE(m.venue_entity_id, '') AS venue_entity_id, COALESCE(m.venue_slug, '') AS venue_slug, COALESCE(m.venue_text, '') AS venue_text, ` +
	`COALESCE(h.venue_name, '') AS venue_name, r.home_score, r.away_score, COALESCE(r.score_text, '') AS score_text, m.sync IN ('create','update') AS pending ` +
	`FROM fx_matches m JOIN fx_sides h ON h.id = m.home_side_id JOIN fx_sides a ON a.id = m.away_side_id ` +
	`JOIN fx_seasons s ON s.id = m.season_id LEFT JOIN fx_competitions c ON c.id = m.competition_id LEFT JOIN fx_results r ON r.id = m.result_id ` +
	`WHERE m.entity_id IS NOT NULL AND m.sync <> 'delete' AND NOT s.deleting ` +
	`AND ($1::text = '' OR h.team_slug = $1::text OR a.team_slug = $1::text) ` +
	`AND ($2::bigint = 0 OR m.competition_id = $2::bigint) AND ($3::bigint = 0 OR m.season_id = $3::bigint) ` +
	`AND ($4::text = '' OR ($4::text = 'home' AND CASE WHEN $1::text = '' THEN h.team_slug IS NOT NULL ELSE h.team_slug = $1::text END) ` +
	`OR ($4::text = 'away' AND CASE WHEN $1::text = '' THEN a.team_slug IS NOT NULL ELSE a.team_slug = $1::text END)) ` +
	`AND ($5::timestamptz IS NULL OR m.kickoff >= $5::timestamptz) AND ($6::timestamptz IS NULL OR m.kickoff < $6::timestamptz) ` +
	`AND (($7::text = 'results' AND m.state = 'played') OR ($7::text = 'scheduled' AND m.state = 'scheduled') ` +
	`OR ($7::text = 'fixtures' AND m.state <> 'played') OR $7::text = 'any') ` +
	`AND (NOT $14::boolean OR h.team_slug IS NOT NULL OR a.team_slug IS NOT NULL) ` +
	`AND ($15::text = '' OR m.entity_id = $15::text) ` +
	`AND ($11::text = '' OR m.slug = $11::text) ` +
	`AND ($12::text = '' OR (h.name = $12::text AND a.name = $13::text) OR (h.name = $13::text AND a.name = $12::text)) ` +
	`ORDER BY 1 LIMIT $9::int OFFSET $10::int) x`

// loadMatches reads the rows of a filter with one query. more reports a row
// past the limit.
func loadMatches(f matchFilter) (rows []pubMatch, more bool, err error) {
	limit := f.Limit
	if limit < 1 {
		limit = pageSize
	}
	var from, to any
	if !f.From.IsZero() {
		from = timeArg(f.From)
	}
	if !f.To.IsZero() {
		to = timeArg(f.To)
	}
	err = dbJSON(matchSQL, &rows, f.Team, f.Competition, f.Season, f.Venue, from, to, f.Mode, f.Desc, limit+1, f.Offset,
		f.Slug, f.Pair[0], f.Pair[1], f.Ours, f.EntityID)
	if err != nil {
		return nil, false, err
	}
	if len(rows) > limit {
		rows, more = rows[:limit], true
	}
	return rows, more, nil
}

// perspective names the side the reader cares about: the filtered team's,
// else the one side that has a team entry. A match between two of ours, or
// between none, has no side.
func perspective(r pubMatch, team string) string {
	if team != "" {
		switch {
		case r.Home.TeamSlug == team:
			return "home"
		case r.Away.TeamSlug == team:
			return "away"
		}
		return ""
	}
	h, a := r.Home.TeamSlug != "", r.Away.TeamSlug != ""
	switch {
	case h && !a:
		return "home"
	case a && !h:
		return "away"
	}
	return ""
}

// outcome is "W", "D" or "L" for the side us, from the numeric scores. A
// free-text score carries no outcome: the table has no column for one.
func outcome(r pubMatch, us string) string {
	if us == "" || r.HomeScore == nil || r.AwayScore == nil {
		return ""
	}
	diff := *r.HomeScore - *r.AwayScore
	if us == "away" {
		diff = -diff
	}
	switch {
	case diff > 0:
		return "W"
	case diff < 0:
		return "L"
	}
	return "D"
}

// scoreText is "3-1" from numeric scores, else the free text as entered.
func scoreText(r pubMatch) string {
	if r.HomeScore != nil && r.AwayScore != nil {
		return strconv.Itoa(*r.HomeScore) + "-" + strconv.Itoa(*r.AwayScore)
	}
	return r.ScoreText
}

// stateOff reports a match that will not be played as planned.
func stateOff(state string) bool {
	return state == "postponed" || state == "cancelled" || state == "abandoned"
}
