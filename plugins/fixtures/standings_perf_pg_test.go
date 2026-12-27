package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// seedTablesLoad seeds 20 divisions of 12 sides in one competition, every pair meeting home and away,
// every match played: 2,640 matches with results. It uses set-based SQL only.
func (e *pgEnv) seedTablesLoad() (season int64) {
	e.t.Helper()
	season = e.must(`INSERT INTO fx_seasons (name) VALUES ('2026/27') RETURNING id`)
	comp := e.must(`INSERT INTO fx_competitions (season_id, name) VALUES ($1, 'League') RETURNING id`, season)
	e.must(`INSERT INTO fx_divisions (competition_id, name, sort) SELECT $1, 'Division ' || g, g FROM generate_series(1, 20) g`, comp)
	e.must(`INSERT INTO fx_sides (season_id, division_id, name) SELECT $1, d.id, 'Side ' || d.id || '-' || g `+
		`FROM fx_divisions d, generate_series(1, 12) g`, season)
	e.must(`INSERT INTO fx_matches (season_id, competition_id, division_id, home_side_id, away_side_id, kickoff, slug, state, sync) `+
		`SELECT $1, $2, h.division_id, h.id, a.id, now() - interval '3 hours' - (h.id % 200 || ' days')::interval, `+
		`'m-' || h.id || '-' || a.id, 'played', 'none' FROM fx_sides h JOIN fx_sides a ON a.division_id = h.division_id AND a.id <> h.id`, season, comp)
	e.must(`INSERT INTO fx_results (match_id, home_score, away_score, outcome, source, entered_by) ` +
		`SELECT m.id, m.id % 4, m.id % 3, CASE WHEN m.id % 4 > m.id % 3 THEN 'home' WHEN m.id % 4 < m.id % 3 THEN 'away' ELSE 'draw' END, 'office', 'seed' ` +
		`FROM fx_matches m`)
	e.must(`UPDATE fx_matches m SET result_id = r.id FROM fx_results r WHERE r.match_id = m.id`)
	return season
}

// median of the elapsed times.
func median(d []time.Duration) time.Duration {
	s := slices.Clone(d)
	slices.Sort(s)
	return s[len(s)/2]
}

// pageTitlesAndRows is what two renders of a page must agree on.
func pageTitlesAndRows(t *testing.T, tables any) string {
	t.Helper()
	raw, err := json.Marshal(tables)
	if err != nil {
		t.Fatal(err)
	}
	var in []struct {
		Title string          `json:"title"`
		Rows  json.RawMessage `json:"rows"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(in)
	return string(out)
}

func TestTablesLoadPG(t *testing.T) {
	e := openPG(t)
	season := e.seedTablesLoad()
	if n := e.count(`SELECT count(*) FROM fx_matches WHERE result_id IS NOT NULL`); n != 2640 {
		t.Fatalf("%d seeded results", n)
	}
	if n := e.count(`SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname IN ` +
		`('fx_matches_division', 'fx_matches_home_side', 'fx_matches_away_side', 'fx_matches_result')`); n != 4 {
		t.Fatalf("%d of the 4 match indexes exist", n)
	}
	inner := callHost
	var queries int
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery {
			queries++
		}
		return inner(fn, args, out)
	}
	const runs = 5
	measure := func(f func()) (int, time.Duration) {
		var times []time.Duration
		var last int
		for i := 0; i < runs; i++ {
			queries = 0
			start := time.Now()
			f()
			times = append(times, time.Since(start))
			last = queries
		}
		return last, median(times)
	}

	var oldTables []map[string]any
	oldQ, oldT := measure(func() {
		list, err := listDivisions(season, 0)
		if err != nil || len(list) != 20 {
			t.Fatalf("divisions %d, %v", len(list), err)
		}
		oldTables = oldTables[:0]
		for _, d := range list[:maxSectionDivisions] {
			tab, err := loadDivisionData(d.ID, time.UTC)
			if err != nil {
				t.Fatal(err)
			}
			oldTables = append(oldTables, map[string]any{"title": tab.Title, "rows": rowViews(tab.Rows)})
		}
	})

	query := map[string]string{"season": fmt.Sprint(season)}
	var cold map[string]any
	coldQ, coldT := measure(func() {
		e.must(`DELETE FROM fx_standings_cache`)
		cold = standingsContent(query)
	})
	warmQ, warmT := measure(func() {
		if got := standingsContent(query); got["tables"] == nil {
			t.Fatalf("warm content %v", got)
		}
	})
	warm := standingsContent(query)

	t.Logf("tables 20x12: 0.1.1 %d queries %v; 0.1.2 cold %d %v, warm %d %v", oldQ, oldT, coldQ, coldT, warmQ, warmT)
	if oldQ != 13 || coldQ > 3 || warmQ != 1 {
		t.Errorf("queries: old %d (want 13), cold %d (want <= 3), warm %d (want 1)", oldQ, coldQ, warmQ)
	}
	if warmT >= oldT {
		t.Errorf("warm %v is not faster than the old path %v", warmT, oldT)
	}
	want := pageTitlesAndRows(t, oldTables)
	if got := pageTitlesAndRows(t, cold["tables"]); got != want {
		t.Error("the cold render differs from the old path")
	}
	if got := pageTitlesAndRows(t, warm["tables"]); got != want {
		t.Error("the warm render differs from the old path")
	}
	if cold["notice"] != "Showing 1-12 of 20 divisions." || warm["notice"] != cold["notice"] {
		t.Errorf("notice %v / %v", cold["notice"], warm["notice"])
	}
}
