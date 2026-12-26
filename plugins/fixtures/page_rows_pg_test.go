package main

import (
	"fmt"
	"testing"
	"time"
)

// pgFixture is a league whose first two sides are ours.
type pgFixture struct {
	e *pgEnv
	l league
}

func newPGFixture(t *testing.T, sides int) pgFixture {
	e := openPG(t)
	l := e.seedLeague("2026", sides)
	e.must(`UPDATE fx_sides SET team_slug = 'first-team', venue_name = 'Millfield' WHERE id = $1`, l.sides[0])
	e.must(`UPDATE fx_sides SET team_slug = 'reserves' WHERE id = $1`, l.sides[1])
	return pgFixture{e, l}
}

// match seeds one published match (entry created, nothing pending).
func (p pgFixture) match(home, away int, kickoff time.Time, state string) int64 {
	p.e.t.Helper()
	n := p.e.count(`SELECT count(*) FROM fx_matches`)
	return p.e.must(`INSERT INTO fx_matches (season_id, competition_id, division_id, home_side_id, away_side_id, kickoff, state, slug, entity_id, sync) `+
		`VALUES ($1, $2, $3, $4, $5, $6::timestamptz, $7, $8, $9, 'none') RETURNING id`,
		p.l.season, p.l.comp, p.l.div, p.l.sides[home], p.l.sides[away], timeArg(kickoff), state,
		fmt.Sprintf("m-%d", n+1), fmt.Sprintf("e-%d", n+1))
}

func (p pgFixture) result(id int64, home, away int) {
	rid := p.e.must(`INSERT INTO fx_results (match_id, home_score, away_score, source) VALUES ($1, $2, $3, 'office') RETURNING id`, id, home, away)
	p.e.must(`UPDATE fx_matches SET result_id = $2 WHERE id = $1 RETURNING id`, id, rid)
}

func TestPGLoadMatchesWindowAndFilters(t *testing.T) {
	p := newPGFixture(t, 4)
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// The window starts at local midnight on a date the clocks change in.
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, loc)
	day := func(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, loc) }
	p.match(0, 2, day(24, 14), "scheduled") // yesterday: out
	p.match(0, 2, day(25, 9), "scheduled")
	p.match(3, 1, day(30, 14), "scheduled")
	p.match(2, 0, time.Date(2026, 11, 8, 23, 0, 0, 0, loc), "postponed") // 25 h before the window ends
	p.match(0, 2, time.Date(2026, 11, 9, 0, 30, 0, 0, loc), "scheduled") // after the window: out
	played := p.match(0, 3, day(20, 14), "played")
	p.result(played, 3, 1)
	rows, more, err := loadMatches(pageWindow(matchFilter{}, modeFixtures, at, loc))
	if err != nil || more || len(rows) != 3 {
		t.Fatalf("window: %d rows, more %v, err %v", len(rows), more, err)
	}
	if rows[0].Slug != "m-2" || rows[2].State != "postponed" || rows[2].EntityID == "" {
		t.Fatalf("window rows %+v", rows)
	}
	if rows[0].Home.Name != "Side 01" || rows[0].Home.TeamSlug != "first-team" || rows[0].Away.TeamSlug != "" || rows[0].VenueName != "Millfield" {
		t.Fatalf("sides %+v", rows[0])
	}
	// A chosen filter opens the end of the window.
	rows, _, err = loadMatches(pageWindow(parseFilter(map[string]string{"team": "first-team"}), modeFixtures, at, loc))
	if err != nil || len(rows) != 3 {
		t.Fatalf("team first-team: %d rows, want 3 (25 Oct, 8 Nov, 9 Nov)", len(rows))
	}
	rows, _, _ = loadMatches(pageWindow(matchFilter{Team: "first-team", Venue: "away"}, modeFixtures, at, loc))
	if len(rows) != 1 || rows[0].State != "postponed" {
		t.Fatalf("away only: %+v", rows)
	}
	rows, _, _ = loadMatches(pageWindow(matchFilter{Venue: "home"}, modeFixtures, at, loc))
	if len(rows) != 2 { // 25 Oct and 9 Nov: the other two have an opponent at home
		t.Fatalf("home only: %d rows, want 2", len(rows))
	}
	rows, _, _ = loadMatches(pageWindow(matchFilter{Competition: p.l.comp + 99}, modeFixtures, at, loc))
	if len(rows) != 0 {
		t.Fatalf("unknown competition: %d rows", len(rows))
	}
	rows, _, _ = loadMatches(pageWindow(matchFilter{Season: p.l.season, Competition: p.l.comp}, modeFixtures, at, loc))
	if len(rows) != 4 {
		t.Fatalf("season+competition: %d rows, want 4", len(rows))
	}
	// Results: newest first, with scores.
	rows, _, err = loadMatches(pageWindow(matchFilter{}, modeResults, at, loc))
	if err != nil || len(rows) != 1 || rows[0].HomeScore == nil || *rows[0].HomeScore != 3 {
		t.Fatalf("results %+v, err %v", rows, err)
	}
	if got := outcome(rows[0], perspective(rows[0], "")); got != "W" || scoreText(rows[0]) != "3-1" {
		t.Fatalf("outcome %q score %q", got, scoreText(rows[0]))
	}
}

func TestPGLoadMatchesHidesUnpublished(t *testing.T) {
	p := newPGFixture(t, 3)
	soon := time.Now().Add(48 * time.Hour)
	p.match(0, 2, soon, "scheduled")
	pending := p.match(0, 2, soon.Add(time.Hour), "scheduled")
	gone := p.match(0, 2, soon.Add(2*time.Hour), "scheduled")
	p.e.must(`UPDATE fx_matches SET entity_id = NULL, sync = 'create' WHERE id = $1 RETURNING id`, pending)
	p.e.must(`UPDATE fx_matches SET sync = 'delete' WHERE id = $1 RETURNING id`, gone)
	rows, _, err := loadMatches(matchFilter{Mode: modeFixtures})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %d, err %v: only the published match shows", len(rows), err)
	}
}

func TestPGLoadMatchesPaging(t *testing.T) {
	p := newPGFixture(t, 3)
	start := time.Now().Add(24 * time.Hour)
	for i := 0; i < pageSize+1; i++ {
		p.match(0, 2, start.Add(time.Duration(i)*time.Hour), "scheduled")
	}
	f := matchFilter{Mode: modeFixtures, Limit: pageSize}
	rows, more, err := loadMatches(f)
	if err != nil || len(rows) != pageSize || !more {
		t.Fatalf("page 1: %d rows, more %v, err %v", len(rows), more, err)
	}
	f.Offset = pageSize
	rows, more, err = loadMatches(f)
	if err != nil || len(rows) != 1 || more {
		t.Fatalf("page 2: %d rows, more %v, err %v", len(rows), more, err)
	}
}
