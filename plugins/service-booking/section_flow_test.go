package main

import (
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// flowFuncs is the funcs the host gives a plugin template: the menu part's
// sections call them, the flow sections use none.
var flowFuncs = sectionFuncs

// parseFlow parses one section file with the stub funcs.
func parseFlow(t *testing.T, file string) *template.Template {
	t.Helper()
	tpl, err := template.New(filepath.Base(file)).Funcs(flowFuncs).ParseFiles(file)
	if err != nil {
		t.Fatalf("%s does not parse: %v", file, err)
	}
	return tpl
}

// renderFlow renders section-<name> with the given content.
func renderFlow(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	var sb strings.Builder
	err := parseFlow(t, "sections/"+name+".html").ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": content})
	if err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here.
func TestFlowSectionsAvoidBannedMarkup(t *testing.T) {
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
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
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
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		parseFlow(t, file)
	}
}

func slotsContent() map[string]any {
	return map[string]any{
		"steps":       flowSteps(1, false),
		"action":      routePrefix + routeHold,
		"service_ids": []string{"colour", "cut"},
		"staff":       "2", "date": "2027-01-15", "ft": "123.abc",
		"services": []map[string]any{{"name": "Root colour", "minutes_text": "1 h 30", "remove_href": "/appointments?service=cut"}},
		"people":   []map[string]any{{"name": "Anyone", "href": "/appointments", "current": true}, {"name": "Priya", "href": "/appointments?staff=1", "current": false}},
		"days": []map[string]any{
			{"label": "Thu 14", "href": "/appointments?date=2027-01-14", "current": false, "empty": false},
			{"label": "Fri 15", "href": "/appointments?date=2027-01-15", "current": true, "empty": false},
			{"label": "Sat 16", "href": "/appointments?date=2027-01-16", "current": false, "empty": true},
		},
		"times": []map[string]any{{"label": "09:00", "value": "2027-01-15T09:00:00Z"}, {"label": "11:15", "value": "2027-01-15T11:15:00Z"}},
		"add":   []map[string]any{{"name": "Cut", "href": "/appointments?service=colour,cut"}},
	}
}

func TestSlotsSectionIsAPlainForm(t *testing.T) {
	out := renderFlow(t, "sbk_slots", slotsContent())
	for _, want := range []string{
		`<form method="post" action="/p/service-booking/book/hold">`,
		`<input type="radio" name="start" value="2027-01-15T09:00:00Z" required>`,
		`<input type="radio" name="start" value="2027-01-15T11:15:00Z" required>`,
		`<input type="hidden" name="service" value="colour">`, `<input type="hidden" name="service" value="cut">`,
		`<input type="hidden" name="staff" value="2">`, `<input type="hidden" name="date" value="2027-01-15">`,
		`<input type="hidden" name="ft" value="123.abc">`, `name="website"`,
		`<a href="/appointments?date=2027-01-15" aria-current="date">Fri 15</a>`, `<span aria-disabled="true">Sat 16</span>`,
		`aria-current="step"`, `class="sbk sbk-slots"`, `class="sbk-slot"`, `<summary>Add another service</summary>`,
		`Root colour`, `<button type="submit">Continue</button>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("slots section lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "<script") || regexp.MustCompile(`(?i)\son\w+=`).MatchString(out) {
		t.Errorf("slots section has script or an event attribute:\n%s", out)
	}
}

func TestSlotsSectionEscapesValues(t *testing.T) {
	c := slotsContent()
	c["problem"] = `<img src=x onerror=alert(1)>`
	c["ft"] = `"><script>x</script>`
	out := renderFlow(t, "sbk_slots", c)
	if strings.Contains(out, "<img") || strings.Contains(out, "<script") {
		t.Errorf("a value was not escaped:\n%s", out)
	}
}

func TestSlotsSectionChooseAndEmpty(t *testing.T) {
	out := renderFlow(t, "sbk_slots", map[string]any{"steps": flowSteps(1, false),
		"choose_action": "/appointments", "ask_postcode": true,
		"choose": []map[string]any{
			{"id": "clean", "name": "Clean", "description": "Team of 2", "meta": "5 h · £245"},
			{"id": "cut", "name": "Cut", "meta": "1 h"}}})
	for _, want := range []string{`<form method="get" action="/appointments">`, `<input type="radio" name="service" value="clean" required>`,
		`<span class="sbk-desc">Team of 2</span>`, `<small class="sbk-meta">5 h · £245</small>`, `name="postcode"`, `<button type="submit">Next</button>`} {
		if !strings.Contains(out, want) {
			t.Errorf("choose view lacks %q:\n%s", want, out)
		}
	}
	if out := renderFlow(t, "sbk_slots", map[string]any{"steps": flowSteps(1, false), "choose_action": "/appointments",
		"choose": []map[string]any{{"id": "cut", "name": "Cut", "meta": "1 h"}}}); strings.Contains(out, "postcode") {
		t.Errorf("a salon list asks for a postcode:\n%s", out)
	}
	c := slotsContent()
	c["times"], c["no_times"] = nil, "No times this day. Pick another day."
	out = renderFlow(t, "sbk_slots", c)
	if strings.Contains(out, "<form") || !strings.Contains(out, "No times this day") {
		t.Errorf("no times view:\n%s", out)
	}
}

func TestNoticeSection(t *testing.T) {
	out := renderFlow(t, "sbk_notice", map[string]any{"title": "Call to book", "text": "Call us.", "tel": "+447700900123",
		"phone": "07700 900123", "back": "/appointments", "back_label": "Book an appointment", "mailto": "desk@salon.example.test"})
	for _, want := range []string{`class="sbk sbk-notice"`, `<a href="tel:&#43;447700900123">07700 900123</a>`, `<a href="mailto:desk@salon.example.test">`,
		`<a href="/appointments">Book an appointment</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("notice lacks %q:\n%s", want, out)
		}
	}
	if out := renderFlow(t, "sbk_notice", map[string]any{}); strings.TrimSpace(out) != "" {
		t.Errorf("an empty notice rendered %q", out)
	}
}

// A radio and its text sit in one label inside one block, so the circle and
// the time cannot land on different lines.
func TestSlotRadiosShareALabel(t *testing.T) {
	out := renderFlow(t, "sbk_slots", slotsContent())
	re := regexp.MustCompile(`<div class="sbk-slot"><label><input type="radio"[^>]*> [^<]+</label></div>`)
	if n := len(re.FindAllString(out, -1)); n < 2 {
		t.Errorf("want each time radio and text in one label in one block, matched %d:\n%s", n, out)
	}
}

func TestSlotsSectionShowsEndTotalAndChoice(t *testing.T) {
	c := slotsContent()
	c["total"] = "2 h 30 in total"
	c["times"] = []map[string]any{{"label": "11:15", "end": "13:45", "value": "2027-01-15T11:15:00Z"}}
	out := renderFlow(t, "sbk_slots", c)
	for _, want := range []string{"11:15 to 13:45", "2 h 30 in total",
		`<strong><a href="/appointments?date=2027-01-15" aria-current="date">Fri 15</a></strong>`,
		`<strong><a href="/appointments" aria-current="true">Anyone</a></strong>`} {
		if !strings.Contains(out, want) {
			t.Errorf("slots section lacks %q:\n%s", want, out)
		}
	}
}

func TestDetailsFieldsAreStacked(t *testing.T) {
	out := renderFlow(t, "sbk_details", map[string]any{"token": "t", "steps": flowSteps(2, false), "action": "/x", "summary": "s", "policy": "p"})
	for _, f := range []string{`name="name"`, `name="email"`, `name="phone"`} {
		if !regexp.MustCompile(`<p><label>[^<]*<input [^>]*` + f + `[^>]*></label></p>`).MatchString(out) {
			t.Errorf("details field %s is not in its own block:\n%s", f, out)
		}
	}
}

func TestNoticeCallbackButtonFallsBackToEmail(t *testing.T) {
	out := renderFlow(t, "sbk_notice", map[string]any{"title": "Outside", "text": "x", "back": "/appointments", "back_label": "Back",
		"mailto": "hi@example.test", "callback": true})
	if !strings.Contains(out, `<a class="sbk-button" href="mailto:hi@example.test">Ask us to call you back</a>`) {
		t.Errorf("notice:\n%s", out)
	}
}
