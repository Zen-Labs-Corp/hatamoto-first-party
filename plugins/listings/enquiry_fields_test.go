package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestExtraRowsInStaffMail(t *testing.T) {
	file := map[string]any{"id": "f1", "name": "a.jpg", "size": 10.0, "type": "image/jpeg"}
	ev := sdk.FormSubmittedEvent{SubmissionID: "s1", Fields: map[string]any{
		"name": "Ann Example", "email": "ann@example.com", "deposit": 1500.0, "term": "48",
		"annual_amount": 8000.0, "consent": true, "photo_1": file, "photo_2": []any{file},
		"Bad Key": "x", "note": "<b>x</b>",
	}}
	text, html := staffBody(defaultSettings(), nil, "finance", ev, "Example Homes")
	for _, want := range []string{"Deposit: 1500", "Term: 48", "Annual amount: 8000", "Files: 2 attached", "Type: Finance"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	for _, bad := range []string{"Consent", "Bad Key", "f1", "a.jpg"} {
		if strings.Contains(text, bad) || strings.Contains(html, bad) {
			t.Errorf("mail holds %q", bad)
		}
	}
	if strings.Contains(html, "<b>") || !strings.Contains(html, "&lt;b&gt;") {
		t.Errorf("html does not escape the answer: %s", html)
	}
}

func TestExtraRowsLimits(t *testing.T) {
	fields := map[string]any{"aa_long": strings.Repeat("é", 500)}
	for i := 0; i < 40; i++ {
		fields["k"+string(rune('a'+i/26))+string(rune('a'+i%26))] = "v"
	}
	rows := extraRows(fields)
	if len(rows) != maxExtraFields {
		t.Fatalf("%d rows, want %d", len(rows), maxExtraFields)
	}
	for _, r := range rows {
		if r.Label == "Aa long" {
			if n := len([]rune(r.Value)); n != 200 {
				t.Errorf("long value has %d runes, want 200", n)
			}
			return
		}
	}
	t.Error("long answer missing")
}

func TestSubjectForOtherKinds(t *testing.T) {
	s := defaultSettings()
	if got := staffSubject(s, "finance", nil, "Example Homes"); got != "Finance: Example Homes" {
		t.Errorf("finance subject = %q", got)
	}
	if got := staffSubject(s, "", nil, ""); got != "Enquiry" {
		t.Errorf("empty kind subject = %q", got)
	}
	if got := staffSubject(s, "site_visit", nil, ""); got != "Enquiry" {
		t.Errorf("site_visit subject = %q", got)
	}
}
