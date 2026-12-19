package main

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestResponsesCSVGuardsFormulasAndListsFiles(t *testing.T) {
	rows := []responseRow{
		{SubmissionID: "1", FormSlug: "apply", Stage: "", Note: "@sum", ReceivedAt: "2027-01-02T10:00:00+00:00"},
		{SubmissionID: "2", FormSlug: "apply", Stage: "hired", ReceivedAt: "2027-01-01T10:00:00Z"},
	}
	subs := map[string]map[string]submission{"apply": {"1": {Data: map[string]any{
		"name": "=cmd|' /C calc'!A0", "email": "a@example.org", "message": "hi\nthere",
		"cv": map[string]any{"id": "f", "name": "cv one.pdf", "size": 5.0, "type": "application/pdf"},
	}}}}
	out, err := responsesCSV(rows, subs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, csvBOM+"received_utc,stage,name,email,phone,message,files,note\n") {
		t.Errorf("head = %.80q", out)
	}
	for _, want := range []string{"2027-01-02T10:00:00Z,new,'=cmd", "a@example.org", "cv one.pdf", "'@sum"} {
		if !strings.Contains(out, want) {
			t.Errorf("CSV lacks %q:\n%s", want, out)
		}
	}
}

func TestResponsesCSVLeavesOutGoneRows(t *testing.T) {
	rows := []responseRow{
		{SubmissionID: "1", FormSlug: "apply", ReceivedAt: "2027-01-02T10:00:00Z"},
		{SubmissionID: "2", FormSlug: "apply", Stage: "hired", ReceivedAt: "2027-01-01T10:00:00Z"},
	}
	subs := map[string]map[string]submission{"apply": {"1": {Data: map[string]any{"name": "Pat"}}}}
	out, err := responsesCSV(rows, subs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "2027-01-02T10:00:00Z,new,Pat") || strings.Contains(out, "2027-01-01T10:00:00Z") {
		t.Errorf("CSV = %q", out)
	}
}

func respCSVRequest(signedIn bool) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: "GET", Pattern: "/c/responses.csv", Query: map[string][]string{"e": {"p1"}}, Cookies: map[string]string{}}
	if signedIn {
		r.Cookies["sid"] = testSID
	}
	return r
}

func TestResponsesCSVRouteAnswers(t *testing.T) {
	dashHost(t, true, `[{"id":1,"submission_id":"5","form_slug":"apply","stage":"","note":"","file_field":"","received_at":"2027-01-01T10:00:00Z","declined":false}]`, "null", nil)
	withSubmissions(t, []string{"n5"}, nil)
	r := serveResponsesCSV(respCSVRequest(true))
	if r.Status != 200 || !strings.Contains(r.Body, "2027-01-01T10:00:00Z,new,x") || r.Headers["Cache-Control"] != "no-store" {
		t.Errorf("CSV = %d %q", r.Status, r.Body)
	}
	if r := serveResponsesCSV(respCSVRequest(false)); r.Status != 404 {
		t.Errorf("signed out = %d, want 404", r.Status)
	}
}

func TestResponsesCSVRouteNotMineIs404(t *testing.T) {
	dashHost(t, true, "null", "null", nil)
	if r := serveResponsesCSV(respCSVRequest(true)); r.Status != 404 {
		t.Errorf("not mine = %d, want 404", r.Status)
	}
}

func TestResponsesCSVRouteIncompleteReadIs503(t *testing.T) {
	dashHost(t, true, `[{"id":1,"submission_id":"nope","form_slug":"apply","stage":"","note":"","file_field":"","received_at":"2027-01-01T10:00:00Z","declined":false}]`, "null", nil)
	all := make([]string, 6000)
	for i := range all {
		all[i] = fmt.Sprintf("n%d", 100+i)
	}
	withSubmissions(t, all, nil)
	if r := serveResponsesCSV(respCSVRequest(true)); r.Status != 503 {
		t.Errorf("incomplete read = %d, want 503", r.Status)
	}
}

func TestResponsesCSVMessageFallsBackToNote(t *testing.T) {
	rows := []responseRow{
		{SubmissionID: "1", FormSlug: "apply", ReceivedAt: "2027-01-02T10:00:00Z"},
		{SubmissionID: "2", FormSlug: "apply", ReceivedAt: "2027-01-03T10:00:00Z"},
		{SubmissionID: "3", FormSlug: "apply", ReceivedAt: "2027-01-04T10:00:00Z"},
	}
	subs := map[string]map[string]submission{"apply": {
		"1": {Data: map[string]any{"note": "Hi"}},
		"2": {Data: map[string]any{"message": "A", "note": "B"}},
		"3": {Data: map[string]any{"note": "=1+1"}},
	}}
	out, err := responsesCSV(rows, subs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2027-01-02T10:00:00Z,new,,,,Hi,,", "2027-01-03T10:00:00Z,new,,,,A,,", "2027-01-04T10:00:00Z,new,,,,'=1+1,,"} {
		if !strings.Contains(out, want) {
			t.Errorf("CSV lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, ",B,") {
		t.Errorf("note shown beside a message:\n%s", out)
	}
}
