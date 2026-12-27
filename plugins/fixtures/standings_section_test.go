package main

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"os"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func renderStandings(t *testing.T, content map[string]any) string {
	t.Helper()
	raw, err := os.ReadFile("sections/standings_table.html")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := template.New("s").Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "section-standings_table", map[string]any{"Content": content}); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func sampleContent(deductions []string) map[string]any {
	return map[string]any{"empty": "No tables yet.", "tables": []map[string]any{{
		"title": "League Division 1", "updated": "Last updated 12 Dec", "deductions": deductions,
		"rows": []map[string]any{{"pos": 1, "team": "Home FC", "p": 3, "w": 2, "d": 1, "l": 0, "f": 7, "a": 3, "gd": "+4", "pts": 7}},
	}}}
}

func TestStandingsSectionMarkup(t *testing.T) {
	out := renderStandings(t, sampleContent(nil))
	for _, want := range []string{"<table", "<caption>League Division 1</caption>", `<th scope="col">#</th>`, `<th scope="row" class="fx-team">Home FC</th>`,
		"@media (max-width:599px)", "Last updated 12 Dec", "&#43;4"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, key := range []string{"P", "GD", "Pts"} {
		if m := regexp.MustCompile(`<th scope="col"( class="[^"]*")?><abbr title="[^"]*">` + key + `</abbr>`).FindStringSubmatch(out); m == nil || strings.Contains(m[1], "fx-col-x") {
			t.Errorf("%s column missing or hidden on small screens: %q", key, m)
		}
	}
	for _, key := range []string{"W", "D", "L", "F", "A"} {
		if !regexp.MustCompile(`<th scope="col" class="fx-col-x"><abbr title="[^"]*">` + key + `</abbr>`).MatchString(out) {
			t.Errorf("%s column lacks fx-col-x", key)
		}
	}
	if n := strings.Count(out, `class="fx-col-x">`); n != 10 {
		t.Errorf("%d hidden cells, want 5 heads and 5 cells", n)
	}
	for _, banned := range []string{"<script", "<svg", "<dialog", "<template"} {
		if strings.Contains(strings.ToLower(out), banned) {
			t.Errorf("output holds %q", banned)
		}
	}
	if regexp.MustCompile(`(?i)\son[a-z]+\s*=`).MatchString(out) {
		t.Error("output holds an event handler attribute")
	}
	raw, _ := os.ReadFile("sections/standings_table.html")
	if regexp.MustCompile(`<[^>]*\{\{[^"'}]*\}\}[^"']*>`).MatchString(strings.ReplaceAll(string(raw), `"{{`, `"`)) {
		t.Error("an action sits inside a tag outside a quoted value")
	}
	if out := renderStandings(t, map[string]any{"empty": "No tables yet."}); !strings.Contains(out, "<p>No tables yet.</p>") {
		t.Errorf("empty: %s", out)
	}
}

func TestStandingsSectionPrintsDeductionReason(t *testing.T) {
	out := renderStandings(t, sampleContent([]string{"Home FC: 3 points deducted, late fees (Dec)."}))
	i, j := strings.Index(out, "</table>"), strings.Index(out, `<ul class="fx-deductions">`)
	if i < 0 || j < i || !strings.Contains(out[j:], "late fees") {
		t.Fatalf("deduction not printed under the table: %s", out)
	}
}

func TestStandingsContentFailsOpen(t *testing.T) {
	calls := fakeHost(func(fn, sql string, out any) error {
		if fn == sdk.FnDBQuery {
			return errors.New("secret detail")
		}
		return nil
	})
	got := standingsContent(map[string]string{"season": "x"})
	if got["empty"] != "Tables are not available right now." || got["tables"] != nil {
		t.Fatalf("content %v", got)
	}
	for _, c := range *calls {
		if c.fn == sdk.FnLog && strings.Contains(c.args["message"].(string), "secret") {
			t.Error("the log line carries the error text")
		}
	}
}

// tablesJSON is the answer of sqlTablesData: total divisions, n of them on the page, each a typed-in table.
func tablesJSON(total, n int) string {
	div := `{"id":%d,"title":"League Division %d","rules":{"win":3,"draw":1,"loss":0,"forfeit":0,"bonus":false,"tie_breakers":[]},` +
		`"sides":[],"results":[],"deductions":[],"manual":[{"position":1,"team":"Home FC","played":2,"won":2,"goals_for":5,"goals_against":1,"points":6}],"updated_on":"2026-12-12"}`
	parts := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		parts = append(parts, fmt.Sprintf(div, i, i))
	}
	return fmt.Sprintf(`{"gen":1,"total":%d,"divisions":[%s]}`, total, strings.Join(parts, ","))
}

func TestStandingsContentPages(t *testing.T) {
	for _, tc := range []struct {
		name         string
		query        map[string]string
		total, on    int
		offset       int
		notice       string
		prev, more   string
		wantNoNotice bool
	}{
		{"one page", nil, 5, 5, 0, "", "", "", true},
		{"page 1 of 2", map[string]string{"season": "4"}, 20, 12, 0, "Showing 1-12 of 20 divisions.", "", "/tables?page=2&season=4", false},
		{"page 2 of 2", map[string]string{"season": "4", "competition": "7", "page": "2"}, 20, 8, 12, "Showing 13-20 of 20 divisions.",
			"/tables?competition=7&season=4", "", false},
		{"junk page", map[string]string{"page": "x'\"<"}, 20, 12, 0, "Showing 1-12 of 20 divisions.", "", "/tables?page=2", false},
		{"page over the cap", map[string]string{"page": "51"}, 20, 12, 0, "Showing 1-12 of 20 divisions.", "", "/tables?page=2", false},
	} {
		calls := fakeHost(func(fn, sql string, out any) error { return queryCells(tablesJSON(tc.total, tc.on))(fn, sql, out) })
		got := standingsContent(tc.query)
		if tables, _ := got["tables"].([]map[string]any); len(tables) != tc.on {
			t.Errorf("%s: %d tables", tc.name, len(tables))
		}
		if n, _ := got["notice"].(string); n != tc.notice {
			t.Errorf("%s: notice %q", tc.name, n)
		}
		href := func(k string) string {
			m, _ := got[k].(map[string]any)
			h, _ := m["href"].(string)
			return h
		}
		if href("prev") != tc.prev || href("more") != tc.more {
			t.Errorf("%s: prev %q more %q", tc.name, href("prev"), href("more"))
		}
		var data []hostCall
		for _, c := range *calls {
			if c.fn == sdk.FnDBQuery && strings.HasPrefix(c.args["sql"].(string), "WITH l AS") {
				data = append(data, c)
			}
		}
		if len(data) != 1 || data[0].args["args"].([]any)[2] != float64(tc.offset) {
			t.Errorf("%s: %d data calls, want 1 at offset %d", tc.name, len(data), tc.offset)
		}
	}
}

func TestStandingsNoticeAndLinksRender(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error { return queryCells(tablesJSON(20, 8))(fn, sql, out) })
	out := renderStandings(t, standingsContent(map[string]string{"page": "2"}))
	for _, want := range []string{`<p class="fx-note">Showing 13-20 of 20 divisions.</p>`, `<a class="fx-more" href="/tables">Previous divisions</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "More divisions") {
		t.Error("last page links on")
	}
	if one := renderStandings(t, sampleContent(nil)); strings.Contains(one, "fx-note") || strings.Contains(one, "fx-more") {
		t.Error("a single page prints a notice or links")
	}
}

func TestStandingsContentBuildsRows(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error {
		return queryCells(tablesJSON(1, 1))(fn, sql, out)
	})
	got := standingsContent(map[string]string{"season": "1", "competition": "junk"})
	tables, _ := got["tables"].([]map[string]any)
	if len(tables) != 1 || tables[0]["updated"] != "Last updated 12 Dec" || tables[0]["manual"] != true {
		t.Fatalf("content %v", got)
	}
}

func TestStandingsTablesWired(t *testing.T) {
	fakeHost(func(fn, sql string, out any) error {
		return queryCells(tablesJSON(1, 1))(fn, sql, out)
	})
	in := sdk.PageContext{Path: "/tables", Blocks: []sdk.Block{{ID: "kit", Type: "standings_table", Title: "League"}}}
	out, err := pageFilter(in)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].ID != "kit" || out.Blocks[0].Title != "League" {
		t.Fatalf("blocks %+v, %v", out.Blocks, err)
	}
	if tables, _ := out.Blocks[0].Content["tables"].([]map[string]any); len(tables) != 1 {
		t.Fatalf("content %v", out.Blocks[0].Content)
	}
	bare, _ := pageFilter(sdk.PageContext{Path: "/tables"})
	if len(bare.Blocks) != 1 || bare.Blocks[0].Type != "standings_table" || bare.Blocks[0].Content["title"] != "Tables" {
		t.Fatalf("appended block %+v", bare.Blocks)
	}
}
