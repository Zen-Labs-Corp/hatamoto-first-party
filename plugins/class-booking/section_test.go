package main

import (
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// sectionFuncs stubs the plugin's template funcs, which only the host defines.
var sectionFuncs = template.FuncMap{
	"plugin_class_booking_next_sessions": func(string) string { return "Mon 07:00, Wed 07:00" },
	"plugin_class_booking_teaches":       func(string) string { return "Reformer Foundations Mon 07:00" },
	"plugin_class_booking_room_from_price": func(id string) string {
		if id == "none" {
			return ""
		}
		return "from EUR 25 an hour"
	},
}

// parseSection parses one section file with the stub funcs.
func parseSection(t *testing.T, file string) *template.Template {
	t.Helper()
	tpl, err := template.New(filepath.Base(file)).Funcs(sectionFuncs).ParseFiles(file)
	if err != nil {
		t.Fatalf("%s does not parse: %v", file, err)
	}
	return tpl
}

// renderSection renders section-<name>. The content goes through JSON first,
// as it does on the way to the host.
func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	var viaJSON map[string]any
	if err := json.Unmarshal(raw, &viaJSON); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	err = parseSection(t, "sections/"+name+".html").ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": viaJSON})
	if err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, bad := range []string{"<textarea", "<script", "<style", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:", "tabindex"} {
			if strings.Contains(strings.ToLower(src), bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		define := "section-" + strings.TrimSuffix(filepath.Base(file), ".html")
		if !strings.Contains(src, `{{define "`+define+`"}}`) {
			t.Errorf("%s does not define %s", file, define)
		}
		// Printing actions sit in text or whole quoted attribute values only.
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		parseSection(t, file)
	}
}

// scheduleFixture is the schedule content of the window fixture on Thu 10 Dec
// 2026, 06:00 Berlin, with one full and one cancelled session added.
func scheduleFixture(t *testing.T, q scheduleQuery) map[string]any {
	t.Helper()
	s := testSettings(t)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, s.Loc)
	nowT := today.Add(6 * time.Hour)
	rows := windowFixture(s.Loc)
	rows[1].SpacesLeft = 3
	rows[2].SpacesLeft = 0
	rows[3].Status = "cancelled"
	return buildSchedule(rows, q, s, s.lastWeek(), today, nowT)
}

func TestClassScheduleSectionRenders(t *testing.T) {
	out := renderSection(t, "class_schedule", scheduleFixture(t, scheduleQuery{Day: "2026-12-10", Class: "c1"}))
	if n := strings.Count(out, "<h3>"); n != 1 || !strings.Contains(out, "<h3>Thursday 10 December</h3>") {
		t.Errorf("day headings: %d\n%s", n, out)
	}
	if strings.Count(out, "<li class=\"cb-row") != 2 {
		t.Errorf("want 2 rows for class c1 on the day:\n%s", out)
	}
	for _, want := range []string{
		`<li class="cb-row is-full is-waitlist">`, `<span class="cb-spaces cb-full">Full</span>`,
		`href="/book?session=3&amp;step=waitlist">Waitlist</a>`, `<span class="cb-spaces">4 left</span>`, `href="/book?session=1">Book</a>`,
		`<a href="/schedule?class=c1&amp;day=2026-12-10" aria-current="date">Thu 10</a>`,
		`<option value="c1" selected>Reformer</option>`, `<option value="" selected>Any</option>`,
		`<input type="hidden" name="day" value="2026-12-10">`, `datetime="2026-12-10T07:00:00&#43;01:00"`,
		`Whole week</a>`, `Next week</a>`, `aria-label="Class schedule"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	if strings.Count(out, `aria-current="date"`) != 1 {
		t.Error("exactly one tab carries aria-current")
	}
	if strings.Contains(out, "Previous week") || strings.Contains(out, "<script") || strings.Contains(out, "tabindex") {
		t.Error("unexpected markup")
	}
	if strings.Contains(out, "Mat</strong>") {
		t.Error("the class filter let another class through")
	}
}

func TestClassScheduleCancelledRow(t *testing.T) {
	out := renderSection(t, "class_schedule", scheduleFixture(t, scheduleQuery{Day: "2026-12-11"}))
	if !strings.Contains(out, `<li class="cb-row is-cancelled">`) || !strings.Contains(out, ">Cancelled</span>") {
		t.Errorf("cancelled row:\n%s", out)
	}
	if strings.Contains(out, "/book?session=4") {
		t.Error("a cancelled class offers an action")
	}
}

func TestClassScheduleEmptyContent(t *testing.T) {
	for name, c := range map[string]map[string]any{"nil": nil, "empty": {}} {
		if got := strings.TrimSpace(renderSection(t, "class_schedule", c)); got != "" {
			t.Errorf("%s content printed %q", name, got)
		}
	}
	out := renderSection(t, "class_schedule", scheduleFixture(t, scheduleQuery{Class: "zzz"}))
	if !strings.Contains(out, "Nothing matches these filters.") || !strings.Contains(out, `href="/schedule">Show all</a>`) {
		t.Errorf("empty state:\n%s", out)
	}
}

func TestClassTodaySection(t *testing.T) {
	s := testSettings(t)
	nowT := time.Date(2026, 12, 10, 6, 0, 0, 0, s.Loc)
	rows := windowFixture(s.Loc)[:3]
	rows[2].SpacesLeft = 0
	out := renderSection(t, "class_today", buildToday(rows, s, nowT))
	for _, want := range []string{`class="cb cb-schedule"`, "<h2>Today</h2>", "Reformer", "Full", `<a href="/schedule">Full schedule</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	if strings.Count(out, "<li ") != 3 {
		t.Errorf("rows:\n%s", out)
	}
	empty := renderSection(t, "class_today", buildToday(nil, s, nowT))
	if !strings.Contains(empty, "No more classes today") || !strings.Contains(empty, `href="/schedule"`) || strings.Contains(empty, "<ul>") {
		t.Errorf("empty today:\n%s", empty)
	}
	if got := strings.TrimSpace(renderSection(t, "class_today", nil)); got != "" {
		t.Errorf("nil content printed %q", got)
	}
}
