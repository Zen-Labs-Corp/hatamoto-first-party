package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"os"
	"regexp"
	"strings"
	"testing"
)

const weekFull = `{"heading":"This week","days":[{"label":"Sun 14 Dec","rows":[` +
	`{"time":"9:00","title":"Morning session","url":"/events/am","badges":["PT"],"venue":"Main","changed":true,"status":"Cancelled"},` +
	`{"time":"11:00","title":"Plain <b>row</b>"}]}],"more":{"url":"/times","label":"All times"}}`

var weekClasses = []string{
	"hm-ec-week", "hm-ec-week__day", "hm-ec-week__row", "hm-ec-week__time", "hm-ec-week__title",
	"hm-ec-week__badge", "hm-ec-week__venue", "hm-ec-week__changed", "hm-ec-week__status", "hm-ec-week__more",
}

// weekTemplate parses a file with only what a plugin template has: the
// builtins and the plugin's own func (core adds nothing else, so fromJSON is
// unknown here as it is in core). The func answers from fixture through the
// real weekPart; an empty or bad fixture is no list.
func weekTemplate(t *testing.T, file, name string, fixture *string) *template.Template {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	funcs := template.FuncMap{
		"plugin_event_calendar_week_times": func(args ...any) string {
			var out weekOut
			if json.Unmarshal([]byte(*fixture), &out) != nil || len(out.Days) == 0 {
				return ""
			}
			rest := make([]json.RawMessage, 0, len(args))
			for _, a := range args[6:] {
				raw, _ := json.Marshal(a)
				rest = append(rest, raw)
			}
			return weekPart(out, rest)
		},
	}
	tpl, err := template.New(name).Funcs(funcs).Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

func runWeek(t *testing.T, tpl *template.Template, name string, data any) string {
	t.Helper()
	var out bytes.Buffer
	var err error
	if name == "" {
		err = tpl.Execute(&out, data)
	} else {
		err = tpl.ExecuteTemplate(&out, name, data)
	}
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	return out.String()
}

func TestWeekTemplateRules(t *testing.T) {
	for _, file := range []string{"sections/week_times.html", "partials/week_times.html"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		low := strings.ToLower(src)
		for _, bad := range []string{"<script", "style=", "<style", "<form", "javascript:"} {
			if strings.Contains(low, bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son[a-z]+=`).MatchString(src) {
			t.Errorf("%s contains an event handler attribute", file)
		}
		if m := regexp.MustCompile(`<[^>{]*\{\{-?\s*(if|with|range|else|end)\b`).FindString(src); m != "" {
			t.Errorf("%s: control action inside a tag: %q", file, m)
		}
		opens := strings.Count(src, "{{if ") + strings.Count(src, "{{- if ") + strings.Count(src, "{{with ") + strings.Count(src, "{{- with ") + strings.Count(src, "{{range ") + strings.Count(src, "{{- range ")
		ends := strings.Count(src, "{{end}}") + strings.Count(src, "{{- end}}") + strings.Count(src, "{{- end -}}")
		if strings.HasPrefix(src, "{{define") {
			ends-- // closes the define
		}
		if opens != ends {
			t.Errorf("%s: %d openers, %d ends", file, opens, ends)
		}
		for _, m := range regexp.MustCompile(`class="([^"]+)"`).FindAllStringSubmatch(src, -1) {
			if !contains(weekClasses, m[1]) {
				t.Errorf("%s: class %q is not in the contract", file, m[1])
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestWeekTemplatesPrintTheRows(t *testing.T) {
	fixture := weekFull
	sec := weekTemplate(t, "sections/week_times.html", "s", &fixture)
	got := runWeek(t, sec, "section-week_times", map[string]any{"Content": map[string]any{}})
	for _, c := range weekClasses {
		if !strings.Contains(got, `"`+c+`"`) {
			t.Errorf("section lacks class %q:\n%s", c, got)
		}
	}
	for _, want := range []string{"<h2>This week</h2>", "<h3>Sun 14 Dec</h3>", `href="/events/am"`, "New time", "Cancelled", "Plain &lt;b&gt;row&lt;/b&gt;", `href="/times">All times</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "<li ") != 2 || strings.Count(got, `<span class="hm-ec-week__title">`) != 1 {
		t.Errorf("rows:\n%s", got)
	}
}

func TestWeekPartialMatchesTheSection(t *testing.T) {
	fixture := strings.Replace(weekFull, `"heading":"This week",`, "", 1)
	sec := weekTemplate(t, "sections/week_times.html", "s", &fixture)
	par := weekTemplate(t, "partials/week_times.html", "plugin/event_calendar/week_times", &fixture)
	a := runWeek(t, sec, "section-week_times", map[string]any{"Content": map[string]any{}})
	b := runWeek(t, par, "", map[string]any{})
	if a != b || a == "" {
		t.Errorf("section:\n%s\npartial:\n%s", a, b)
	}
}

func TestWeekTemplatesPrintNothingWithoutRows(t *testing.T) {
	for _, fixture := range []string{"", "not json", "null"} {
		fixture := fixture
		sec := weekTemplate(t, "sections/week_times.html", "s", &fixture)
		par := weekTemplate(t, "partials/week_times.html", "p", &fixture)
		if got := runWeek(t, sec, "section-week_times", map[string]any{"Content": map[string]any{}}); strings.TrimSpace(got) != "" {
			t.Errorf("section printed %q", got)
		}
		if got := runWeek(t, par, "", map[string]any{}); strings.TrimSpace(got) != "" {
			t.Errorf("partial printed %q", got)
		}
	}
}

func TestWeekSectionToleratesMissingProps(t *testing.T) {
	fixture := weekFull
	sec := weekTemplate(t, "sections/week_times.html", "s", &fixture)
	for _, data := range []any{map[string]any{"Content": map[string]any{}}, map[string]any{"Content": map[string]any{"days": 14.0}}} {
		if got := runWeek(t, sec, "section-week_times", data); !strings.Contains(got, "hm-ec-week") {
			t.Errorf("data %v printed %q", data, got)
		}
	}
}

func TestWeekMoreLinkOnlyWhenSet(t *testing.T) {
	fixture := strings.Replace(weekFull, `,"more":{"url":"/times","label":"All times"}`, "", 1)
	sec := weekTemplate(t, "sections/week_times.html", "s", &fixture)
	if got := runWeek(t, sec, "section-week_times", map[string]any{"Content": map[string]any{}}); strings.Contains(got, "hm-ec-week__more") {
		t.Errorf("more link without more:\n%s", got)
	}
}
