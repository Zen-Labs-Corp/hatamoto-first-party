package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const rowsJSON = `[{"entity_id":"e1","slug":"home-fc-v-away-town-2026-12-13","kickoff":"2026-12-13T14:00:00Z","state":"scheduled",` +
	`"home":{"name":"Home FC","team_slug":"first-team"},"away":{"name":"Away Town","team_slug":""},"competition":"County League 2",` +
	`"venue_text":"Millfield","home_score":3,"away_score":1}]`

// pageHost answers the page queries: rows, then the two filter lists.
func pageHost(rows string, failRows bool) *[]hostCall {
	return fakeHost(func(fn, sql string, out any) error {
		switch {
		case fn == sdk.FnLog:
			return nil
		case fn == sdk.FnSettingsGet:
			return json.Unmarshal([]byte(`{"timezone":"Europe/London"}`), out)
		case strings.Contains(sql, "FROM fx_matches"):
			if failRows {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "db down"}
			}
			return jsonRow(out, rows)
		case strings.Contains(sql, "DISTINCT ON (team_slug)"):
			return jsonRow(out, `[{"slug":"first-team","name":"First team"}]`)
		case strings.Contains(sql, "FROM fx_competitions"):
			return jsonRow(out, `[{"id":7,"name":"County League 2"}]`)
		}
		return nil
	})
}

func jsonRow(out any, cell string) error {
	return json.Unmarshal([]byte(`{"rows":[[`+cell+`]]}`), out)
}

func hostSQL(calls []hostCall) string {
	var all []string
	for _, c := range calls {
		if s, ok := c.args["sql"].(string); ok {
			all = append(all, s)
		}
	}
	return strings.Join(all, "\n")
}

func TestPageFilterOtherPathsUntouched(t *testing.T) {
	calls := pageHost(rowsJSON, false)
	for _, path := range []string{"/", "/tables", "/matches/x", "/schedule"} {
		in := sdk.PageContext{Path: path, Blocks: []sdk.Block{{ID: "b", Type: "text"}}}
		out, err := pageFilter(in)
		if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "text" {
			t.Fatalf("%s: %+v, %v", path, out.Blocks, err)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("%d host calls for pages that are not ours", len(*calls))
	}
}

func TestPageFilterAppendsBlockAndFills(t *testing.T) {
	pageHost(rowsJSON, false)
	out, err := pageFilter(sdk.PageContext{Path: "/fixtures"})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("blocks %+v, %v", out.Blocks, err)
	}
	b := out.Blocks[0]
	if b.Type != "fixtures_list" || b.ID != mainBlockID || b.Content["title"] != "Fixtures" {
		t.Fatalf("block %+v", b)
	}
	rows := b.Content["rows"].([]map[string]any)
	if len(rows) != 1 || rows[0]["home"] != "Home FC" || rows[0]["time"] != "14:00" || rows[0]["day"] != "SUN" ||
		rows[0]["url"] != "/matches/home-fc-v-away-town-2026-12-13" || rows[0]["venue_label"] != "H" ||
		rows[0]["where"] != "Millfield · County League 2" {
		t.Fatalf("row %+v", rows[0])
	}
}

func TestPageFilterReplacesExistingBlock(t *testing.T) {
	pageHost(rowsJSON, false)
	in := sdk.PageContext{Path: "/results", Blocks: []sdk.Block{
		{ID: "intro", Type: "text"}, {ID: "kit", Type: "results_list", Title: "Latest"},
	}}
	out, _ := pageFilter(in)
	if len(out.Blocks) != 2 || out.Blocks[1].ID != "kit" || out.Blocks[1].Title != "Latest" || out.Blocks[1].Content["rows"] == nil {
		t.Fatalf("blocks %+v", out.Blocks)
	}
	if _, has := out.Blocks[1].Content["title"]; has {
		t.Fatal("an existing block keeps its own heading")
	}
	if in.Blocks[1].Content != nil {
		t.Fatal("input page was changed")
	}
	row := out.Blocks[1].Content["rows"].([]map[string]any)[0]
	if row["score"] != "3-1" || row["outcome"] != "W" || row["outcome_cls"] != "is-win" {
		t.Fatalf("result row %+v", row)
	}
}

func TestPageFilterIgnoresBadQuery(t *testing.T) {
	calls := pageHost(`[]`, false)
	out, _ := pageFilter(sdk.PageContext{Path: "/fixtures", Query: map[string]string{
		"team": "<script>alert(1)</script>", "venue": "x\"onmouseover=\"", "competition": "1 OR 1=1", "page": "-1",
	}})
	raw, _ := json.Marshal(out.Blocks)
	if strings.Contains(string(raw), "script") || strings.Contains(string(raw), "onmouseover") || strings.Contains(string(raw), "OR 1") {
		t.Fatalf("query echoed: %s", raw)
	}
	if sql := hostSQL(*calls); strings.Contains(sql, "script") || strings.Contains(sql, "OR 1=1") {
		t.Fatal("query reached the SQL text")
	}
	c := out.Blocks[0].Content
	if c["empty"] != "No fixtures in the next 14 days." {
		t.Fatalf("empty %v", c["empty"])
	}
	for _, l := range c["filters"].([]map[string]any) {
		if strings.ContainsAny(l["href"].(string), "<\"' ") {
			t.Fatalf("link %v", l)
		}
	}
}

func TestFilterLinksKeepOtherChoices(t *testing.T) {
	f := matchFilter{Team: "first-team", Venue: "home", Page: 3}
	links := filterLinks("/fixtures", f, filterOptions{Teams: []namedSlug{{"first-team", "First team"}, {"reserves", "Reserves"}}})
	want := map[string]string{
		"All":        "/fixtures",
		"First team": "/fixtures?team=first-team&venue=home",
		"Reserves":   "/fixtures?team=reserves&venue=home",
		"Home":       "/fixtures?team=first-team&venue=home",
		"Away":       "/fixtures?team=first-team&venue=away",
	}
	for _, l := range links {
		if w := want[l["label"].(string)]; w != l["href"] {
			t.Errorf("%v: href %v, want %v", l["label"], l["href"], w)
		}
	}
	if !links[1]["current"].(bool) || links[2]["current"].(bool) || links[0]["current"].(bool) {
		t.Errorf("current flags %+v", links)
	}
}

func TestListContentPaging(t *testing.T) {
	lp := listPages["/fixtures"]
	f := matchFilter{Team: "first-team", Page: 2}
	c := listContent("/fixtures", lp, f, nil, true, time.UTC, filterOptions{})
	if c["prev_href"] != "/fixtures?team=first-team" || c["next_href"] != "/fixtures?page=3&team=first-team" || c["empty"] != lp.emptyFiltered {
		t.Fatalf("paging %v %v %v", c["prev_href"], c["next_href"], c["empty"])
	}
	c = listContent("/fixtures", lp, matchFilter{}, nil, false, time.UTC, filterOptions{})
	if c["prev_href"] != nil || c["next_href"] != nil {
		t.Fatalf("first and last page have links: %v", c)
	}
}

func TestPageFilterFailsOpen(t *testing.T) {
	pageHost(rowsJSON, true)
	in := sdk.PageContext{Path: "/fixtures", Blocks: []sdk.Block{{ID: "x", Type: "text"}}}
	out, err := pageFilter(in)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].ID != "x" {
		t.Fatalf("host error: %+v, %v", out.Blocks, err)
	}
	// A panic in the loader leaves the page as it was.
	callHost = func(string, any, any) error { panic("boom") }
	out, err = pageFilter(in)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].ID != "x" {
		t.Fatalf("panic: %+v, %v", out.Blocks, err)
	}
}
