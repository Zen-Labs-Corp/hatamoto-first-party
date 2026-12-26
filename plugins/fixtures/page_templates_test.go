package main

import (
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// templateFuncs stubs the five funcs the way a theme sees them. Each answers
// from a table keyed by name and last argument, and counts the calls.
func templateFuncs(answers map[string]string, calls *int) template.FuncMap {
	fm := template.FuncMap{}
	for _, name := range []string{"next_match", "last_result", "upcoming", "form", "match"} {
		fm["plugin_fixtures_"+name] = func(args ...any) string {
			*calls++
			key := name
			if len(args) > 0 {
				if s, ok := args[len(args)-1].(string); ok && name != "form" {
					key += " " + s
				}
			}
			return answers[key]
		}
	}
	return fm
}

func parseFiles(t *testing.T, files ...string) *template.Template {
	t.Helper()
	calls := 0
	tpl := template.New("t").Funcs(templateFuncs(map[string]string{}, &calls))
	tpl, err := tpl.ParseFiles(files...)
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

func renderWith(t *testing.T, files []string, name string, data any, answers map[string]string) (string, int) {
	t.Helper()
	calls := 0
	tpl, err := template.New("t").Funcs(templateFuncs(answers, &calls)).ParseFiles(files...)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, name, data); err != nil {
		t.Fatal(err)
	}
	return sb.String(), calls
}

var actionInTag = regexp.MustCompile(`<[^>]*\{\{-? *(if|range|with|template)\b`)

// TestTemplatesAreNamedAndStructured: every file defines exactly the name the
// host derives from it, uses no banned markup and puts no control action in a tag.
func TestTemplatesAreNamedAndStructured(t *testing.T) {
	want := map[string]string{}
	for _, f := range mustGlob(t, "sections/*.html") {
		want[f] = `{{define "section-` + strings.TrimSuffix(filepath.Base(f), ".html") + `"}}`
	}
	for _, f := range mustGlob(t, "partials/*.html") {
		want[f] = `{{define "plugin/fixtures/` + strings.TrimSuffix(filepath.Base(f), ".html") + `"}}`
	}
	if len(want) < 5 {
		t.Fatalf("templates found: %v", want)
	}
	for file, def := range want {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		if !strings.HasPrefix(src, def) {
			t.Errorf("%s does not start with %s", file, def)
		}
		if strings.Count(src, "{{define") != 1 {
			t.Errorf("%s defines more than one template", file)
		}
		if actionInTag.MatchString(src) {
			t.Errorf("%s has a control action inside a tag", file)
		}
		if bannedMarkup.MatchString(src) {
			t.Errorf("%s carries banned markup", file)
		}
		if strings.Contains(src, "template \"plugin/") && !strings.Contains(src, "plugin/fixtures/") {
			t.Errorf("%s calls another plugin's template", file)
		}
		for _, p := range checkStructure(file, src) {
			t.Error(p)
		}
		parseFiles(t, file)
	}
}

func mustGlob(t *testing.T, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestNextMatchSection(t *testing.T) {
	answers := map[string]string{
		"next_match date": "Sun 13 Dec", "next_match time": "14:00", "next_match url": "/matches/x",
		"next_match opponent": "Away Town", "next_match home_away": "Home", "next_match venue": "Millfield",
	}
	out, _ := renderWith(t, []string{"sections/next_match.html"}, "section-next_match", map[string]any{"Content": map[string]any{"team": "first-team"}}, answers)
	for _, w := range []string{`class="fx fx-next"`, `<time>Sun 13 Dec 14:00</time>`, `<a href="/matches/x">Away Town</a>`, "(Home)", "Millfield"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	// No match, or no content at all: the section prints nothing.
	for _, data := range []any{map[string]any{"Content": map[string]any{}}, map[string]any{}} {
		if out, _ := renderWith(t, []string{"sections/next_match.html"}, "section-next_match", data, map[string]string{}); out != "" {
			t.Errorf("empty answer printed %q", out)
		}
	}
}

func TestTeamPartial(t *testing.T) {
	answers := map[string]string{
		"upcoming date": "Sun 13 Dec", "upcoming time": "14:00", "upcoming url": "/matches/x", "upcoming opponent": "Away Town",
		"upcoming home_away": "Away",
		"last_result score":  "3-1", "last_result date": "Sun 6 Dec", "last_result url": "/matches/y", "last_result opponent": "Rovers",
		"last_result outcome": "W", "form": "W D W",
	}
	data := map[string]any{"Entity": map[string]any{"Slug": "first-team"}}
	out, calls := renderWith(t, []string{"partials/team.html"}, "plugin/fixtures/team", data, answers)
	for _, w := range []string{`class="fx fx-team"`, "Next matches", `<span class="fx-score">3-1</span>`, `<span class="fx-outcome">W</span>`,
		`<p class="fx-form">Form: W D W</p>`, `href="/p/fixtures/calendar/first-team.ics"`, "(Away)"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	if n := strings.Count(out, `<li class="fx-row">`); n != 8 {
		t.Errorf("%d rows, want 3 upcoming and 5 results", n)
	}
	if calls > 70 {
		t.Errorf("%d func calls in one partial", calls)
	}
	// A team with no matches prints no headings and no calendar link.
	out, _ = renderWith(t, []string{"partials/team.html"}, "plugin/fixtures/team", data, map[string]string{})
	if strings.Contains(out, "<h3>") || strings.Contains(out, "calendar") {
		t.Errorf("empty team printed %s", out)
	}
	if out, _ = renderWith(t, []string{"partials/team.html"}, "plugin/fixtures/team", map[string]any{}, answers); out != "" {
		t.Errorf("a page without an entry printed %s", out)
	}
}

func TestMatchPartial(t *testing.T) {
	answers := map[string]string{
		"match last_meeting": "Away Town 1-2 Home FC (Sep 2026)", "match venue": "Millfield",
		"match directions_url": "https://maps.example.com/p", "match calendar_url": "/p/fixtures/calendar/first-team.ics",
		"match state": "Postponed",
	}
	data := map[string]any{"Entity": map[string]any{"Slug": "home-fc-v-away-town-2026-12-13"}}
	out, _ := renderWith(t, []string{"partials/match.html"}, "plugin/fixtures/match", data, answers)
	for _, w := range []string{"Last meeting: Away Town 1-2 Home FC (Sep 2026)", `<a href="https://maps.example.com/p">Directions</a>`,
		`<a href="/p/fixtures/calendar/first-team.ics">Add to calendar</a>`, "Postponed", "Millfield"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	out, _ = renderWith(t, []string{"partials/match.html"}, "plugin/fixtures/match", data, map[string]string{})
	if strings.Contains(out, "<p") || strings.Contains(out, "Directions") {
		t.Errorf("a match with nothing to show printed %s", out)
	}
}
