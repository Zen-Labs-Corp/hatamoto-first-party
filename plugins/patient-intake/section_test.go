package main

import (
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// parseSection parses one section file.
func parseSection(t *testing.T, file string) *template.Template {
	t.Helper()
	tpl, err := template.New(filepath.Base(file)).ParseFiles(file)
	if err != nil {
		t.Fatalf("%s does not parse: %v", file, err)
	}
	return tpl
}

// renderSection renders section-<name> with the given content.
func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	var sb strings.Builder
	err := parseSection(t, "sections/"+name+".html").ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": content})
	if err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) != 5 {
		t.Fatalf("sections found: %d, %v", len(files), err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, bad := range []string{"<textarea", "<script", "<style", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:", "style="} {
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
		if strings.Contains(src, "{{template") {
			t.Errorf("%s calls another template", file)
		}
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		parseSection(t, file)
	}
}

func TestIntakeCTASection(t *testing.T) {
	if got := strings.TrimSpace(renderSection(t, "intake_cta", map[string]any{})); got != "" {
		t.Errorf("no form must render nothing, got %q", got)
	}
	got := renderSection(t, "intake_cta", map[string]any{"form": "new-visit"})
	if !strings.Contains(got, `href="/p/patient-intake/start?f=new-visit"`) || !strings.Contains(got, "pti-cta") {
		t.Errorf("button missing: %s", got)
	}
	got = renderSection(t, "intake_cta", map[string]any{"form": "x", "label": "Custom label", "note": "Custom note"})
	if !strings.Contains(got, "Custom label") || !strings.Contains(got, "Custom note") {
		t.Errorf("custom texts missing: %s", got)
	}
}

// sampleStepContent is a pti_step content map with one field of each kind; the text
// field "city" is invalid.
func sampleStepContent() map[string]any {
	opts := func(id string, vals ...string) []map[string]any {
		var out []map[string]any
		for i, v := range vals {
			out = append(out, map[string]any{"id": id + "-" + string(rune('1'+i)), "value": v, "label": v, "checked": i == 0})
		}
		return out
	}
	return map[string]any{
		"title": "Intake form", "pos": 2, "total": 3, "step": "2", "token": "tok", "action": "/p/patient-intake/step",
		"steps":       []map[string]any{{"title": "One", "current": "false"}, {"title": "Two", "current": "step"}},
		"error_intro": "Please fix the following.",
		"errors":      []map[string]any{{"id": "pti-city", "msg": "Please answer this question."}},
		"next_label":  "Next", "has_back": true, "guardian": true, "guardian_note": "A guardian fills this in.",
		"ask_sign": true, "sign_label": "Type the full name of the parent or guardian to sign",
		"fields": []map[string]any{
			{"text": true, "id": "pti-city", "name": "a.city", "label": "City", "itype": "text", "max": 200, "value": "",
				"invalid": "true", "describedby": "pti-city-err", "errid": "pti-city-err", "error": "Please answer this question.", "required": true},
			{"text": true, "id": "pti-born", "name": "a.born", "label": "Birth date", "itype": "date", "max": 20, "invalid": "false", "describedby": "pti-born-help", "help": "Day, month, year", "helpid": "pti-born-help"},
			{"radio": true, "id": "pti-pick", "name": "a.pick", "label": "Pick", "class": "", "invalid": "false", "options": opts("pti-pick", "a", "b")},
			{"radio": true, "id": "pti-pain", "name": "a.pain", "label": "Pain", "class": "pti-scale", "invalid": "false", "options": opts("pti-pain", "low", "high")},
			{"yesno": true, "id": "pti-smoke", "name": "a.smoke", "label": "Smoke", "invalid": "false", "yes_checked": true, "more": true,
				"more_label": "Tell us more", "more_name": "m.smoke", "more_value": "daily"},
			{"multi": true, "id": "pti-many", "name": "a.many", "label": "Many", "invalid": "false", "options": opts("pti-many", "x", "y")},
			{"consent": true, "id": "pti-c1", "name": "a.c1", "label": "I agree", "version": 3, "body": "Terms text", "invalid": "false", "checked": true},
		},
	}
}

var (
	idRe   = regexp.MustCompile(`\sid="([^"]+)"`)
	forRe  = regexp.MustCompile(`<label for="([^"]+)"`)
	descRe = regexp.MustCompile(`aria-describedby="([^"]+)"`)
)

func TestStepSectionAccessibility(t *testing.T) {
	out := renderSection(t, "pti_step", sampleStepContent())
	ids := map[string]bool{}
	for _, m := range idRe.FindAllStringSubmatch(out, -1) {
		ids[m[1]] = true
	}
	labelled := map[string]bool{}
	for _, m := range forRe.FindAllStringSubmatch(out, -1) {
		if !ids[m[1]] {
			t.Errorf("label for=%q names no element", m[1])
		}
		labelled[m[1]] = true
	}
	for _, in := range regexp.MustCompile(`<input [^>]*>`).FindAllString(out, -1) {
		if strings.Contains(in, `type="hidden"`) {
			continue
		}
		id := regexp.MustCompile(`\sid="([^"]+)"`).FindStringSubmatch(in)
		if id == nil || !labelled[id[1]] {
			t.Errorf("input without a label: %s", in)
		}
	}
	if n := strings.Count(out, "<fieldset"); n != strings.Count(out, "<legend>") || n != 4 {
		t.Errorf("fieldsets %d, legends %d", n, strings.Count(out, "<legend>"))
	}
	for _, m := range descRe.FindAllStringSubmatch(out, -1) {
		if !ids[m[1]] {
			t.Errorf("aria-describedby=%q names no element", m[1])
		}
	}
	city := regexp.MustCompile(`<input [^>]*id="pti-city"[^>]*>`).FindString(out)
	if !strings.Contains(city, `aria-invalid="true"`) || !strings.Contains(city, `aria-describedby="pti-city-err"`) {
		t.Errorf("invalid field: %s", city)
	}
	if !strings.Contains(out, `role="alert"`) || !strings.Contains(out, `href="#pti-city"`) {
		t.Error("error summary missing or not linked to the field")
	}
	if strings.Contains(out, "<textarea") {
		t.Error("textarea rendered")
	}
	for _, want := range []string{`class="pti-progress"`, `aria-current="step"`, `class="pti-guardian"`, `class="pti-sign"`, `class="pti-more"`,
		"pti-consent", "pti-scale", `name="go" value="back"`, `value="daily"`, "Read the consent (v3)", `name="t" value="tok"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(out, ` checked>`)+strings.Count(out, ` checked `) < 4 {
		t.Error("checked states missing")
	}
	// Enter in the form must press Next, so Next is the first button.
	if strings.Index(out, `value="next"`) > strings.Index(out, `value="back"`) {
		t.Error("Next must come first in the markup")
	}
}

func TestStepSectionEscapesValues(t *testing.T) {
	c := sampleStepContent()
	c["fields"].([]map[string]any)[0]["value"] = `"><b>x</b>`
	out := renderSection(t, "pti_step", c)
	if strings.Contains(out, "<b>x</b>") {
		t.Error("value is not escaped")
	}
}

func TestStepSectionStartAndName(t *testing.T) {
	out := renderSection(t, "pti_step", map[string]any{"title": "T", "pos": 1, "total": 1, "step": "1", "form": "f1",
		"action": "/p/patient-intake/step", "ask_name": true, "name_error": "Please type your full name.", "next_label": "Next"})
	for _, want := range []string{`name="f" value="f1"`, `name="_name"`, `aria-describedby="pti-name-err"`, `id="pti-name-err"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, `name="t"`) || strings.Contains(out, `value="back"`) || strings.Contains(out, `role="alert"`) {
		t.Error("token, back button or alert rendered without content")
	}
}

func TestDoneAndNoticeSections(t *testing.T) {
	out := renderSection(t, "pti_done", map[string]any{"title": "Thank you", "who_reads": "The team will read it before your visit.", "contact": "Call 555-0100."})
	if !strings.Contains(out, "pti-done") || !strings.Contains(out, "The team will read it") || !strings.Contains(out, "555-0100") {
		t.Errorf("done: %s", out)
	}
	out = renderSection(t, "pti_notice", map[string]any{"title": "This form is not open", "link": "/", "link_label": "Home", "phone": "Call 555-0100."})
	if !strings.Contains(out, "pti-notice") || !strings.Contains(out, `<a href="/">Home</a>`) {
		t.Errorf("notice: %s", out)
	}
}

func TestUnchangedSection(t *testing.T) {
	out := renderSection(t, "pti_unchanged", map[string]any{
		"title": "<b>Visit</b>", "welcome": "Welcome back, Jane", "text": "Still up to date?",
		"action": "/p/patient-intake/unchanged", "token": "tok123",
		"choices": []map[string]any{
			{"value": "same", "label": "No changes", "id": "pti-go-same"},
			{"value": "changed", "label": "Something changed", "id": "pti-go-changed"},
		},
		"consents": []string{"Privacy v1 still applies"}, "button": "Confirm", "note": "Asked again later.", "phone": "Call 123.",
	})
	for _, want := range []string{
		`action="/p/patient-intake/unchanged"`, `name="t" value="tok123"`,
		`name="go" value="same"`, `name="go" value="changed"`, `required`,
		"Welcome back, Jane", "Privacy v1 still applies", "Confirm", "Call 123.",
		"&lt;b&gt;Visit&lt;/b&gt;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(out, "<b>") {
		t.Error("title not escaped")
	}
}
