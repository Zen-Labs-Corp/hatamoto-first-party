package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const suggestionRow = `{"rows":[{"id":4,"entity_id":"11111111-1111-4111-8111-111111111111","email":"jo@example.com","fields":{"phone":"01234 000000","hours":[{"day":"Monday","opens":"09:00","closes":"17:00"}],"name":"Hijack"},
"status":"open","created_at":"2026-12-17T10:00:00Z","sent_at":null,"decided_at":null}],"counts":{"open":1,"done":0}}`

func suggestAdminHost(t *testing.T, probe error, answer string) *fakeHost {
	h := newFakeHost(t)
	probeAnswers(probe)
	h.answer = func(c call) (string, error) { return answer, nil }
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"id":"p1","schema_slug":"listing","name":"Corran & Daughters","status":"published","attributes":{"phone":"01234 567890"}}`, nil
	}
	return h
}

var phaseDenied = &sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "x"}

func TestSuggestionsAdminOwnerOnly(t *testing.T) {
	h := suggestAdminHost(t, phaseDenied, `{"rows":[],"counts":{}}`)
	for _, u := range []*sdk.HTTPUser{editor, nil} {
		if code, _ := enqGet(t, "/admin/suggestions", u, nil); code != http.StatusForbidden {
			t.Errorf("GET as %v = %d, want 403", u, code)
		}
		if code, _ := enqPost(t, "/admin/suggestions/{id}/{action}", map[string]string{"id": "4", "action": "stage"}, u, ""); code != http.StatusForbidden {
			t.Errorf("stage as %v = %d, want 403", u, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database")
	}
	if code, _ := enqGet(t, "/admin/suggestions", owner, map[string][]string{"status": {"all"}}); code != http.StatusBadRequest {
		t.Errorf("status all = %d, want 400", code)
	}
	for _, sql := range []string{suggestionsAdminSQL, stageSuggestionSQL, declineSuggestionSQL} {
		assertGuardWords(t, sql)
	}
}

func TestSuggestionsAdminDiffAndPayload(t *testing.T) {
	suggestAdminHost(t, phaseDenied, suggestionRow)
	code, body := enqGet(t, "/admin/suggestions", owner, nil)
	if code != http.StatusOK || body["edits_on"] != true {
		t.Fatalf("code %d body %v", code, body)
	}
	row := body["rows"].([]any)[0].(map[string]any)
	if row["email"] != "j••••@example.com" || row["entry"] != "Corran & Daughters" {
		t.Errorf("row = %v", row)
	}
	var phone, hours map[string]any
	for _, d := range row["diff"].([]any) {
		m := d.(map[string]any)
		switch m["field"] {
		case "phone":
			phone = m
		case "hours":
			hours = m
		}
	}
	if phone["current"] != "01234 567890" || phone["suggested"] != "01234 000000" || hours["suggested"] != "Mon 09:00-17:00" {
		t.Errorf("diff = %v %v", phone, hours)
	}
	p, err := decodePayload(row["payload"].(string))
	if err != nil || p.K != "edit" || p.ID != 4 || p.E != catA {
		t.Fatalf("payload %v: %+v", err, p)
	}
	if _, bad := p.F["name"]; bad || p.F["phone"] != "01234 000000" {
		t.Errorf("payload fields = %v", p.F)
	}
}

func TestSuggestionsAdminEditsOff(t *testing.T) {
	suggestAdminHost(t, &sdk.HostError{Code: sdk.ErrUnknownFunction, Message: "x"}, suggestionRow)
	_, body := enqGet(t, "/admin/suggestions", owner, nil)
	row := body["rows"].([]any)[0].(map[string]any)
	if body["edits_on"] != false || row["payload"] != nil || len(row["diff"].([]any)) != 2 {
		t.Errorf("body = %v", body)
	}
}

func TestSuggestionActionStage(t *testing.T) {
	h := suggestAdminHost(t, phaseDenied, "null")
	pv := map[string]string{"id": "4", "action": "stage"}
	stage := func() (int, map[string]any) {
		return enqRun(t, sdk.HTTPRequest{Method: http.MethodPost, Path: "/admin/suggestions/{id}/{action}", Pattern: "/admin/suggestions/{id}/{action}",
			PathValues: pv, User: owner, Query: map[string][]string{"v": {"2027-01-01T09:12:00.123456+00:00"}}})
	}
	if code, body := stage(); code != http.StatusOK || body["status"] != "sent" {
		t.Errorf("stage = %d %v", code, body)
	}
	if c := h.dbCalls()[0]; !strings.Contains(c.sql, "status IN ('open', 'sent')") || !strings.Contains(c.sql, "created_at = $2") || len(c.args) != 2 || c.args[1] != "2027-01-01T09:12:00.123456Z" {
		t.Errorf("stage is not conditional on the version: %s %v", c.sql, c.args)
	}
	// no version, or one that is not a time: refused before any write
	n := len(h.dbCalls())
	if code, _ := enqPost(t, "/admin/suggestions/{id}/{action}", pv, owner, ""); code != http.StatusConflict || len(h.dbCalls()) != n {
		t.Errorf("stage without a version = %d, %d writes", code, len(h.dbCalls())-n)
	}
	// A declined or published row matches no row.
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBExec && strings.Contains(a["sql"].(string), "UPDATE lst_suggestions") {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	if code, _ := stage(); code != http.StatusConflict {
		t.Errorf("stage of a closed row = %d, want 409", code)
	}
}

func TestSuggestionActionDeclineNeedsNote(t *testing.T) {
	h := suggestAdminHost(t, phaseDenied, `{"email":"jo@example.com","entity_id":"p1"}`)
	mm := recordMail(t)
	pv := map[string]string{"id": "4", "action": "decline"}
	for _, body := range []string{`{}`, `{"note":"   "}`, `{"note":"x","extra":1}`, ``} {
		if code, _ := enqPost(t, "/admin/suggestions/{id}/{action}", pv, owner, body); code != http.StatusBadRequest {
			t.Errorf("body %q = %d, want 400", body, code)
		}
	}
	if code, _ := enqPost(t, "/admin/suggestions/{id}/{action}", pv, owner, `{"note":"`+strings.Repeat("x", 1001)+`"}`); code != http.StatusBadRequest {
		t.Errorf("long note = %d, want 400", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused decline reached the database")
	}
	code, _ := enqPost(t, "/admin/suggestions/{id}/{action}", pv, owner, `{"note":"Too <b>vague</b>"}`)
	if code != http.StatusOK || len(h.dbCalls()) != 1 || len(mm.sent) != 1 {
		t.Fatalf("decline = %d, db %d, mail %d", code, len(h.dbCalls()), len(mm.sent))
	}
	m := mm.sent[0]
	if m.To != "jo@example.com" || !strings.Contains(m.Text, "were not published: Too <b>vague</b>") || strings.Contains(m.HTML, "<b>") {
		t.Errorf("mail = %+v", m)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "vague") {
			t.Errorf("log holds the note: %q", l)
		}
	}
	pv["action"] = "purge"
	if code, _ := enqPost(t, "/admin/suggestions/{id}/{action}", pv, owner, ""); code != http.StatusNotFound {
		t.Errorf("unknown action = %d, want 404", code)
	}
}

func TestDeclinedMailEscapes(t *testing.T) {
	m := declinedMail("jo@example.com", "Corran & Daughters", "<b>no</b> & <script>")
	if strings.Contains(m.HTML, "<b>") || strings.Contains(m.HTML, "<script>") || !strings.Contains(m.HTML, "Corran &amp; Daughters") {
		t.Errorf("html = %s", m.HTML)
	}
	if !strings.Contains(m.Text, "<b>no</b>") {
		t.Errorf("text = %s", m.Text)
	}
}

func TestAbbrevDay(t *testing.T) {
	for in, want := range map[string]string{"mon": "Mon", "Monday": "Mon", "sun": "Sun", "other": "other"} {
		if got := abbrevDay(in); got != want {
			t.Errorf("abbrevDay(%q) = %q, want %q", in, got, want)
		}
	}
}
