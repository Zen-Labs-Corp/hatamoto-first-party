package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseFilter(t *testing.T) {
	long := strings.Repeat("a", 300)
	for _, tc := range []struct {
		name string
		q    map[string]string
		want matchFilter
	}{
		{"valid", map[string]string{"team": "first-team", "competition": "7", "season": "2", "venue": "home", "page": "3"},
			matchFilter{Team: "first-team", Competition: 7, Season: 2, Venue: "home", Page: 3}},
		{"injection", map[string]string{"team": "x';drop", "competition": "1;drop", "season": "-3", "venue": "both", "page": "x"}, matchFilter{}},
		{"markup", map[string]string{"team": "<script>", "venue": "<b>"}, matchFilter{}},
		{"long team", map[string]string{"team": long}, matchFilter{}},
		{"upper team", map[string]string{"team": "First"}, matchFilter{}},
		{"huge ints", map[string]string{"competition": "99999999999999999999", "page": "99999"}, matchFilter{}},
		{"page one", map[string]string{"page": "1"}, matchFilter{}},
		{"empty", nil, matchFilter{}},
	} {
		if got := parseFilter(tc.q); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestPageWindow(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-11-01 02:00 local is the end of daylight saving time: the 14-day
	// window from 2026-10-25 ends at local midnight, 25 hours into the last day.
	at := time.Date(2026, 10, 25, 23, 30, 0, 0, loc)
	f := pageWindow(matchFilter{}, modeFixtures, at, loc)
	if want := time.Date(2026, 10, 25, 0, 0, 0, 0, loc); !f.From.Equal(want) {
		t.Errorf("from %v, want %v", f.From, want)
	}
	if want := time.Date(2026, 11, 9, 0, 0, 0, 0, loc); !f.To.Equal(want) {
		t.Errorf("to %v, want %v", f.To, want)
	}
	if f.Limit != pageSize || f.Offset != 0 || f.Desc {
		t.Errorf("paging %+v", f)
	}
	f = pageWindow(matchFilter{Team: "first-team", Page: 3}, modeFixtures, at, loc)
	if !f.To.IsZero() || f.Offset != 2*pageSize {
		t.Errorf("filtered fixtures %+v: want open end and offset 40", f)
	}
	f = pageWindow(matchFilter{}, modeResults, at, loc)
	if !f.Desc || !f.From.Equal(time.Date(2026, 10, 11, 0, 0, 0, 0, loc)) || !f.To.Equal(time.Date(2026, 10, 26, 0, 0, 0, 0, loc)) {
		t.Errorf("results window %+v", f)
	}
	f = pageWindow(matchFilter{Venue: "away"}, modeResults, at, loc)
	if !f.From.IsZero() || f.To.IsZero() {
		t.Errorf("filtered results %+v: want open start", f)
	}
}

func ip(n int) *int { return &n }

func TestOutcomeAndScore(t *testing.T) {
	ours := pubSide{Name: "Home FC", TeamSlug: "first-team"}
	other := pubSide{Name: "Away Town"}
	for _, tc := range []struct {
		name       string
		r          pubMatch
		team, want string
		us         string
		score      string
	}{
		{"home win", pubMatch{Home: ours, Away: other, HomeScore: ip(3), AwayScore: ip(1)}, "", "W", "home", "3-1"},
		{"home draw", pubMatch{Home: ours, Away: other, HomeScore: ip(2), AwayScore: ip(2)}, "", "D", "home", "2-2"},
		{"home loss", pubMatch{Home: ours, Away: other, HomeScore: ip(0), AwayScore: ip(1)}, "", "L", "home", "0-1"},
		{"away win", pubMatch{Home: other, Away: ours, HomeScore: ip(0), AwayScore: ip(1)}, "", "W", "away", "0-1"},
		{"away loss", pubMatch{Home: other, Away: ours, HomeScore: ip(4), AwayScore: ip(1)}, "", "L", "away", "4-1"},
		{"derby", pubMatch{Home: ours, Away: pubSide{Name: "Home FC II", TeamSlug: "reserves"}, HomeScore: ip(1), AwayScore: ip(0)}, "", "", "", "1-0"},
		{"derby with team", pubMatch{Home: ours, Away: pubSide{Name: "Home FC II", TeamSlug: "reserves"}, HomeScore: ip(1), AwayScore: ip(0)}, "reserves", "L", "away", "1-0"},
		{"neutral", pubMatch{Home: other, Away: pubSide{Name: "Third Rovers"}, HomeScore: ip(1), AwayScore: ip(0)}, "", "", "", "1-0"},
		{"free text", pubMatch{Home: ours, Away: other, ScoreText: "245/7 v 198 all out"}, "", "", "home", "245/7 v 198 all out"},
		{"zero scores", pubMatch{Home: ours, Away: other, HomeScore: ip(0), AwayScore: ip(0)}, "", "D", "home", "0-0"},
		{"no result", pubMatch{Home: ours, Away: other}, "", "", "home", ""},
	} {
		us := perspective(tc.r, tc.team)
		if us != tc.us {
			t.Errorf("%s: perspective %q, want %q", tc.name, us, tc.us)
		}
		if got := outcome(tc.r, us); got != tc.want {
			t.Errorf("%s: outcome %q, want %q", tc.name, got, tc.want)
		}
		if got := scoreText(tc.r); got != tc.score {
			t.Errorf("%s: score %q, want %q", tc.name, got, tc.score)
		}
	}
}

func TestStateOff(t *testing.T) {
	for state, want := range map[string]bool{"scheduled": false, "played": false, "postponed": true, "cancelled": true, "abandoned": true} {
		if stateOff(state) != want {
			t.Errorf("stateOff(%q) = %v", state, !want)
		}
	}
}
