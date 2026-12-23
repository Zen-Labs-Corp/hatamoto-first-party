package main

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func quoteEvent() sdk.FormSubmittedEvent {
	return sdk.FormSubmittedEvent{
		FormID: "form-1", FormSlug: "quote-request", SubmissionID: "sub-1",
		SourcePath:  "/get-a-quote",
		SubmittedAt: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC),
		Fields: map[string]any{
			"name": "Priya Shah", "email": " Priya@Example.com ", "phone": "07700 900 214",
			"postcode": "AB1 2CD", "service": "Survey", "message": "Please quote", "urgency": "Soon",
			"photo_1": map[string]any{"id": "f1", "name": "a.jpg", "size": 10.0, "type": "image/jpeg"},
			"photo_2": map[string]any{"id": "f2"},
			"photo_3": nil,
			"consent": true, "best_extra": "evenings",
		},
	}
}

// secretValues are answers that must never reach a log line.
var secretValues = []string{"Priya", "Shah", "example.com", "07700", "900 214", "AB1", "evenings", "sub-1", "form-1"}

func assertNoSecretsInLogs(t *testing.T, h *fakeHost) {
	t.Helper()
	for _, l := range h.logs {
		for _, bad := range secretValues {
			if strings.Contains(l, bad) {
				t.Errorf("log %q carries %q", l, bad)
			}
		}
	}
}

func TestIntakeWatchedFormOneStatement(t *testing.T) {
	h := newFakeHost(t)
	h.forms = `{"items":[{"slug":"quote-request","fields":[{"name":"best_extra","label":"Best time"}]}]}`
	if err := onFormSubmitted(quoteEvent()); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].fn != sdk.FnDBExec {
		t.Fatalf("db calls = %+v, want exactly one db.exec", c)
	}
	if !strings.Contains(c[0].sql, "ON CONFLICT ON CONSTRAINT requests_submission_key DO NOTHING") {
		t.Error("statement lacks the conflict clause")
	}
	if !strings.HasPrefix(c[0].sql, "WITH ") || strings.Count(c[0].sql, ";") != 0 {
		t.Error("statement must be one WITH statement")
	}
	assertGuardWords(t, c[0].sql)
	a := c[0].args
	if len(a) != 17 {
		t.Fatalf("args = %d, want 17", len(a))
	}
	checks := map[int]any{
		0: "form-1", 1: "sub-1", 2: "quote-request", 3: "Priya Shah", 4: "Priya@Example.com",
		5: "priya@example.com", 6: "07700 900 214", 7: "07700900214", 8: "AB1 2CD",
		9: "Survey", 10: "Please quote", 11: "Soon", 12: "Best time: evenings",
		13: 2, 14: true, 15: "/get-a-quote", 16: "2027-01-02T03:04:05Z",
	}
	for i, want := range checks {
		if a[i] != want {
			t.Errorf("arg $%d = %#v, want %#v", i+1, a[i], want)
		}
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestIntakeDuplicateDeliveryWritesNothing(t *testing.T) {
	h := newFakeHost(t)
	deliveries := 0
	h.affected = func(call) int64 {
		deliveries++
		if deliveries == 1 {
			return 1
		}
		return 0
	}
	for range 2 {
		if err := onFormSubmitted(quoteEvent()); err != nil {
			t.Fatal(err)
		}
	}
	c := h.dbCalls()
	if len(c) != 2 || c[0].sql != c[1].sql || len(c[0].args) != len(c[1].args) {
		t.Fatalf("calls = %+v, want two runs of the one statement", c)
	}
	for i := range c[0].args {
		if c[0].args[i] != c[1].args[i] {
			t.Errorf("arg %d differs between deliveries", i+1)
		}
	}
	if len(h.logs) != 0 {
		t.Errorf("a duplicate must not log: %v", h.logs)
	}
	// Every write of the statement hangs on req or on dup being empty.
	if n := strings.Count(c[0].sql, "NOT EXISTS (SELECT 1 FROM dup)"); n != 2 {
		t.Errorf("customer and request inserts must both wait on dup, found %d", n)
	}
	if !strings.Contains(c[0].sql, "FROM req") {
		t.Error("the customer update and the event must be fed by req")
	}
}

func TestIntakeUnwatchedFormLeavesNothing(t *testing.T) {
	h := newFakeHost(t)
	ev := quoteEvent()
	ev.FormSlug = "contact"
	if err := onFormSubmitted(ev); err != nil {
		t.Fatal(err)
	}
	if len(h.dbCalls()) != 0 || h.otherCalls(sdk.FnFormsList) != 0 {
		t.Fatalf("db calls %d, forms.list calls %d, want none", len(h.dbCalls()), h.otherCalls(sdk.FnFormsList))
	}
	if h.otherCalls(sdk.FnSettingsGet) != 1 || len(h.other) != 1 {
		t.Errorf("host calls = %v, want settings.get only", h.other)
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestIntakeFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.settings = ""
	if err := onFormSubmitted(quoteEvent()); err != nil {
		t.Fatal(err)
	}
	if len(h.logs) != 1 || h.logs[0] != "quotes: settings unreadable" || len(h.dbCalls()) != 0 {
		t.Fatalf("settings error: logs %v, db %d", h.logs, len(h.dbCalls()))
	}

	h = newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("duplicate key for Priya@Example.com") }
	if err := onFormSubmitted(quoteEvent()); err != nil {
		t.Fatal(err)
	}
	if len(h.logs) != 1 || h.logs[0] != "quotes: could not store a request" {
		t.Fatalf("db error logs = %v", h.logs)
	}
	assertNoSecretsInLogs(t, h)

	h = newFakeHost(t) // forms.list fails: labels fall back to ids
	if err := onFormSubmitted(quoteEvent()); err != nil {
		t.Fatal(err)
	}
	if c := h.dbCalls(); len(c) != 1 || c[0].args[12] != "best_extra: evenings" {
		t.Fatalf("calls = %+v", c)
	}

	h = newFakeHost(t) // no submission id
	ev := quoteEvent()
	ev.SubmissionID = ""
	if err := onFormSubmitted(ev); err != nil || len(h.dbCalls()) != 0 {
		t.Fatalf("missing id: err %v, db %d", err, len(h.dbCalls()))
	}
	assertNoSecretsInLogs(t, h)
}

func TestBuildIntakeExtrasCap(t *testing.T) {
	fields := map[string]any{}
	for i := range 100 {
		fields["f"+string(rune('a'+i%26))+strings.Repeat("x", i/26)] = strings.Repeat("é", 50) // 100 bytes
	}
	ev := sdk.FormSubmittedEvent{FormID: "f", FormSlug: "quote-request", SubmissionID: "s", Fields: fields}
	in := buildIntake(ev, defaultRequestForms[0], formLayout{})
	if len(in.extras) == 0 || len(in.extras) > maxExtrasBytes || !utf8.ValidString(in.extras) {
		t.Fatalf("extras: %d bytes, valid %v", len(in.extras), utf8.ValidString(in.extras))
	}
	if got := cutBytes("aé", 2); got != "a" {
		t.Errorf("cutBytes split a rune: %q", got)
	}

	cb := sdk.FormSubmittedEvent{FormID: "f", FormSlug: "callback", SubmissionID: "s", Fields: map[string]any{
		"name": "Ana", "phone": "+44 (0)20 7946 0000", "postcode": "ZZ9", "best_time": "Morning", "consent": "on",
		"extra_file": map[string]any{"id": "x"},
	}}
	got := buildIntake(cb, defaultRequestForms[1], formLayout{order: []string{"best_time"}, labels: map[string]string{"best_time": "Best time"}})
	if got.emailKey != "" || got.email != "" || got.phoneKey != "4402079460000" || !got.consent {
		t.Errorf("callback intake = %+v", got)
	}
	if got.extras != "Best time: Morning\nextra_file: (file)" {
		t.Errorf("extras = %q", got.extras)
	}
	if got.submittedAt.IsZero() {
		t.Error("submittedAt must default to now")
	}
}

// TestNoPersonalDataInLogs: every logf call in the intake is a fixed
// sentence with no format verb and no argument.
func TestNoPersonalDataInLogs(t *testing.T) {
	src, err := os.ReadFile("intake.go")
	if err != nil {
		t.Fatal(err)
	}
	calls := regexp.MustCompile(`logf\([^\n]*\)`).FindAllString(string(src), -1)
	if len(calls) == 0 {
		t.Fatal("no logf call found")
	}
	fixed := regexp.MustCompile(`^logf\("(warn|info)", "[^"%]*"\)$`)
	for _, c := range calls {
		if !fixed.MatchString(c) {
			t.Errorf("logf call is not a fixed sentence: %s", c)
		}
	}
}
