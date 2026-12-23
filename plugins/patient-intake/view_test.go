package main

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// everyTypeFlow is a flow whose first step holds the 13 field types, followed
// by a plain step and a guardian-only step.
func everyTypeFlow() *flow {
	d := everyTypeDefinition()
	all := append(append([]field{}, d.Steps[0].Fields...), d.Steps[1].Fields...)
	d.Steps = []formStep{
		{Title: "All types", Fields: all},
		{Title: "Plain", Fields: []field{{Type: typeText, Key: "plain", Label: "Plain"}}},
		{Title: "Guardian", GuardianOnly: true, Fields: []field{{Type: typeText, Key: "g_name", Label: "Guardian name"}}},
	}
	return &flow{Title: "Intake form", PersonName: "Jane Smith", Def: d}
}

func TestStepContentRendersErrorsAccessibly(t *testing.T) {
	f := everyTypeFlow()
	st := f.Def.Steps[0]
	var keys []string
	for _, fd := range st.Fields {
		keys = append(keys, fd.Key)
	}
	if len(st.Fields) != 13 {
		t.Fatalf("step 1 has %d fields, want the 13 types", len(st.Fields))
	}
	errs := map[string]string{keys[2]: "Please answer this question.", keys[0]: "Please answer this question."}
	c := stepContent(f, 1, "e", answers{keys[0]: {"x"}}, errs, false, settings{GuardianAge: 16},
		map[string]consentText{"privacy": {Title: "Privacy", Body: "Privacy body"}}, false, "tok", "", time.UTC)
	out := renderSection(t, "pti_step", c)

	if !strings.Contains(out, `role="alert"`) {
		t.Fatal("no error summary")
	}
	summary := out[strings.Index(out, `role="alert"`):]
	summary = summary[:strings.Index(summary, "</div>")]
	links := regexp.MustCompile(`href="#([^"]+)"`).FindAllStringSubmatch(summary, -1)
	if len(links) != 2 || links[0][1] != "pti-"+keys[0] || links[1][1] != "pti-"+keys[2] {
		t.Fatalf("summary links = %v, want the two fields in order", links)
	}
	for _, k := range []string{keys[0], keys[2]} {
		id := "pti-" + k
		tag := regexp.MustCompile(`<(?:input|fieldset)[^>]*\sid="` + id + `"[^>]*>`).FindString(out)
		if !strings.Contains(tag, `aria-invalid="true"`) {
			t.Errorf("%s not marked invalid: %s", id, tag)
		}
		d := regexp.MustCompile(`aria-describedby="([^"]*)"`).FindStringSubmatch(tag)
		if d == nil || !strings.Contains(d[1], id+"-err") || !strings.Contains(out, `id="`+id+`-err"`) {
			t.Errorf("%s: describedby %v does not reach an existing error", id, d)
		}
	}
	if n := strings.Count(out, `aria-invalid="true"`); n != 2 {
		t.Errorf("%d invalid fields, want 2", n)
	}
	for _, want := range []string{`action="/p/patient-intake/step"`, `name="t" value="tok"`, "Privacy body", `name="step" value="1"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, `name="f"`) {
		t.Error("form slug rendered with a token")
	}
}

func TestStepContentSignLabelAndLastStep(t *testing.T) {
	f := everyTypeFlow()
	s := settings{GuardianAge: 16}
	self := renderSection(t, "pti_step", stepContent(f, 2, "", answers{}, nil, false, s, nil, false, "tok", "", time.UTC))
	if !strings.Contains(self, textSignSelf) || strings.Contains(self, textSignParent) || strings.Contains(self, "pti-guardian") {
		t.Errorf("self sign step: %s", self)
	}
	if !strings.Contains(self, `action="/p/patient-intake/sign"`) || !strings.Contains(self, "Send my form") {
		t.Error("the last visible step must post to sign")
	}
	guard := renderSection(t, "pti_step", stepContent(f, 3, "", answers{}, nil, true, s, nil, false, "tok", "", time.UTC))
	if !strings.Contains(guard, textSignParent) || !strings.Contains(guard, "pti-guardian") || !strings.Contains(guard, "Step 3 of 3") {
		t.Errorf("guardian sign step: %s", guard)
	}
	first := renderSection(t, "pti_step", stepContent(f, 1, "s", answers{}, nil, false, s, nil, false, "tok", "", time.UTC))
	if !strings.Contains(first, `action="/p/patient-intake/step"`) || !strings.Contains(first, "Step 1 of 2") ||
		!strings.Contains(first, textSaved) || strings.Contains(first, `value="back"`) {
		t.Errorf("first step: %s", first)
	}
	big := stepContent(f, 1, "big", answers{}, nil, false, s, nil, false, "tok", "", time.UTC)
	if big["notice"] != textTooLong {
		t.Errorf("big notice = %v", big["notice"])
	}
}

func TestStepContentStartAndSignError(t *testing.T) {
	f := &flow{Title: "Intake form", Def: definition{Version: 1, Steps: []formStep{{Title: "One", Fields: []field{{Type: typeText, Key: "a", Label: "A"}}}}}}
	c := stepContent(f, 1, "e", answers{}, map[string]string{"_name": textNameMissing, "_sign": "Please type your full name."}, false,
		settings{DemoBanner: true}, nil, true, "", "new-visit", time.UTC)
	out := renderSection(t, "pti_step", c)
	for _, want := range []string{`name="f" value="new-visit"`, textNameMissing, `href="#pti-name"`, `href="#pti-sign"`, "Demo site", `id="pti-sign-err"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, `name="t"`) {
		t.Error("token rendered before a response exists")
	}
}

func TestStepContentForLine(t *testing.T) {
	f := everyTypeFlow()
	at := time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)
	f.AppointmentAt = &at
	if got := stepContent(f, 1, "", answers{}, nil, false, settings{}, nil, false, "tok", "", time.UTC)["for"]; got != "For Jane Smith · Wed 14 Jan 10:00" {
		t.Errorf("for = %v", got)
	}
	f.AppointmentAt = nil
	if got := stepContent(f, 1, "", answers{}, nil, false, settings{}, nil, false, "tok", "", time.UTC)["for"]; got != "For Jane Smith" {
		t.Errorf("for = %v", got)
	}
}

func TestDoneContent(t *testing.T) {
	at := time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)
	both := doneContent(&flow{StaffName: "Dr Lee", AppointmentAt: &at}, settings{ContactPhone: "555-0100"}, true, time.UTC)
	if both["who_reads"] != "Dr Lee will read it before you arrive on Wed 14 Jan 10:00." || both["receipt"] == nil ||
		both["contact"] != "Something to add? Call 555-0100." {
		t.Errorf("both = %v", both)
	}
	none := doneContent(&flow{StaffName: "Dr Lee"}, settings{}, false, time.UTC)
	if none["who_reads"] != "The team will read it before your visit." || none["receipt"] != nil || none["contact"] != nil {
		t.Errorf("none = %v", none)
	}
	out := renderSection(t, "pti_done", none)
	if !strings.Contains(out, "Encrypted. Only the team can read your answers.") {
		t.Errorf("done: %s", out)
	}
}

func TestNoticeContent(t *testing.T) {
	with := noticeContent("invalid", settings{ContactPhone: "555-0100"}, "")
	if with["text"] != textInvalid || with["phone"] != "Call 555-0100." {
		t.Errorf("with phone = %v", with)
	}
	if got := invalidText(settings{ContactPhone: "555-0100"}); got != "This link has expired or is not valid. Call 555-0100." {
		t.Errorf("invalidText = %q", got)
	}
	without := noticeContent("invalid", settings{}, "")
	if without["phone"] != nil || invalidText(settings{}) != "This link has expired or is not valid." {
		t.Errorf("without phone = %v", without)
	}
	for kind, title := range map[string]string{"expired": "This form has expired", "sent": "Your form was already sent",
		"closed": "This form is not open", "busy": "Please try again in a little while", "error": "Something went wrong", "other": "Something went wrong"} {
		if got := noticeContent(kind, settings{}, "")["title"]; got != title {
			t.Errorf("%s title = %v", kind, got)
		}
	}
	out := renderSection(t, "pti_notice", noticeContent("sent", settings{}, "/intake/done?t=x"))
	if !strings.Contains(out, `<a href="/intake/done?t=x">What happens next</a>`) {
		t.Errorf("sent notice: %s", out)
	}
}

// emailFlow is a one-step form with two email fields and a text field.
func emailFlow(email string) *flow {
	d := definition{Version: 1, Steps: []formStep{{Title: "One", Fields: []field{
		{Type: typeText, Key: "city", Label: "City"},
		{Type: typeEmail, Key: "mail", Label: "Email"},
		{Type: typeEmail, Key: "mail2", Label: "Second email"},
	}}}}
	return &flow{Title: "Intake form", PersonName: "Jane Smith", PersonEmail: email, Def: d}
}

// fieldValues is the "value" of each text field of a step, by field key.
func fieldValues(c map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range c["fields"].([]map[string]any) {
		out[m["id"].(string)] = m["value"]
	}
	return out
}

// TestStepContentPrefillsEmail: the first email field shows the address the
// person is known by; a saved answer wins; no email field gets nothing.
func TestStepContentPrefillsEmail(t *testing.T) {
	content := func(f *flow, a answers) map[string]any {
		return stepContent(f, 1, "", a, nil, false, settings{GuardianAge: 16}, nil, false, "tok", "", time.UTC)
	}
	got := fieldValues(content(emailFlow("a@example.com"), answers{}))
	if got["pti-mail"] != "a@example.com" || got["pti-mail2"] != "" || got["pti-city"] != "" {
		t.Errorf("empty answers: %v", got)
	}
	got = fieldValues(content(emailFlow("a@example.com"), answers{"mail": {"saved@example.com"}}))
	if got["pti-mail"] != "saved@example.com" || got["pti-mail2"] != "" {
		t.Errorf("saved answer: %v", got)
	}
	got = fieldValues(content(emailFlow(""), nil))
	if got["pti-mail"] != "" {
		t.Errorf("no known email: %v", got)
	}
	f := emailFlow("a@example.com")
	f.Def.Steps[0].Fields = f.Def.Steps[0].Fields[:1]
	if got = fieldValues(content(f, nil)); got["pti-city"] != "" || len(got) != 1 {
		t.Errorf("no email field: %v", got)
	}
}

func TestUnchangedContent(t *testing.T) {
	f := &flow{Title: "First visit", PersonName: "Jane Smith"}
	prior := &priorFull{SubmittedAt: time.Date(2026, 1, 2, 23, 30, 0, 0, time.UTC), ValidMonths: 12}
	texts := map[string]consentText{"privacy": {Title: "Privacy"}}
	pins := []map[string]any{{"key": "privacy", "version": 2}, {"key": "gone", "version": 1}}
	c := unchangedContent(f, prior, texts, pins, "tok", settings{ContactPhone: "123"}, time.UTC)
	if c["welcome"] != "Welcome back, Jane" || c["action"] != routePrefix+routeUnchanged || c["token"] != "tok" ||
		c["text"] != "Your answers from 2 Jan are still up to date. Has anything changed since?" ||
		c["note"] != "These questions are asked again after 12 months." || c["phone"] != "Call 123." {
		t.Errorf("content = %v", c)
	}
	if got := c["consents"].([]string); len(got) != 1 || got[0] != "Privacy v2 still applies" {
		t.Errorf("consents = %v", got)
	}
	if _, ok := unchangedContent(&flow{Title: "T"}, prior, nil, nil, "t", settings{}, time.UTC)["welcome"]; ok {
		t.Error("welcome without a name")
	}
}
