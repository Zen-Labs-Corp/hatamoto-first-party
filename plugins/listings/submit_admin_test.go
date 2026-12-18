package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func bizRows(dupOf string) string {
	return `{"rows":[{"id":6,"email":"jo@example.com","fields":{"name":"Corran & Daughters","attrs":{"categories":["` + catA + `"],"postcode":"KW4 2NP","phone":"01632 960 411"}},
"duplicate_of":"` + dupOf + `","status":"open","created_at":"2026-12-17T10:00:00Z","sent_at":null,"decided_at":null}],"counts":{"open":1,"done":0}}`
}

func bizAdminHost(t *testing.T, probe error, answer string) *fakeHost {
	h := newFakeHost(t)
	probeAnswers(probe)
	h.answer = func(c call) (string, error) { return answer, nil }
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["id"] == catA {
			return `{"id":"` + catA + `","schema_slug":"category","name":"Cafes","status":"published","attributes":{}}`, nil
		}
		return `{"id":"p1","schema_slug":"listing","name":"Corran & Daughters","status":"published","attributes":{}}`, nil
	}
	return h
}

func TestBizAdminOwnerOnly(t *testing.T) {
	h := bizAdminHost(t, phaseDenied, `{"rows":[],"counts":{}}`)
	for _, u := range []*sdk.HTTPUser{editor, nil} {
		if code, _ := enqGet(t, "/admin/submissions", u, nil); code != http.StatusForbidden {
			t.Errorf("GET as %v = %d, want 403", u, code)
		}
		if code, _ := enqPost(t, "/admin/submissions/{id}/{action}", map[string]string{"id": "6", "action": "stage"}, u, ""); code != http.StatusForbidden {
			t.Errorf("stage as %v = %d, want 403", u, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a refused request reached the database")
	}
	for _, sql := range []string{bizAdminSQL, stageBizSQL, declineBizSQL} {
		assertGuardWords(t, sql)
	}
}

func TestBizAdminDuplicateHint(t *testing.T) {
	bizAdminHost(t, phaseDenied, bizRows("p1"))
	_, body := enqGet(t, "/admin/submissions", owner, nil)
	row := body["rows"].([]any)[0].(map[string]any)
	dup := row["duplicate"].(map[string]any)
	if dup["entity"] != "p1" || dup["name"] != "Corran & Daughters" || dup["edit"] != true {
		t.Errorf("duplicate = %v", dup)
	}
	if row["email"] != "j••••@example.com" {
		t.Errorf("email = %v", row["email"])
	}
	var cat string
	for _, a := range row["attrs"].([]any) {
		if m := a.(map[string]any); m["label"] == "Category" {
			cat = m["value"].(string)
		}
	}
	if cat != "Cafes" {
		t.Errorf("category shown as %q", cat)
	}

	bizAdminHost(t, phaseDenied, bizRows("submission:9"))
	_, body = enqGet(t, "/admin/submissions", owner, nil)
	if dup := body["rows"].([]any)[0].(map[string]any)["duplicate"].(map[string]any); dup["submission"] != "9" || dup["entity"] != nil {
		t.Errorf("submission hint = %v", dup)
	}

	bizAdminHost(t, phaseDenied, bizRows(""))
	_, body = enqGet(t, "/admin/submissions", owner, nil)
	if body["rows"].([]any)[0].(map[string]any)["duplicate"] != nil {
		t.Error("a hint without a duplicate")
	}
}

func TestBizAdminPayloadIsDraft(t *testing.T) {
	// Drafts do not need suggested-edit support: the payload is there with the probe off.
	bizAdminHost(t, &sdk.HostError{Code: sdk.ErrUnknownFunction, Message: "x"}, bizRows(""))
	_, body := enqGet(t, "/admin/submissions", owner, nil)
	row := body["rows"].([]any)[0].(map[string]any)
	p, err := decodePayload(row["payload"].(string))
	if err != nil || p.K != "new" || p.ID != 6 || p.N != "Corran & Daughters" {
		t.Fatalf("payload %v: %+v", err, p)
	}
	if p.F["postcode"] != "KW4 2NP" || p.F["categories"] == nil {
		t.Errorf("payload fields = %v", p.F)
	}
}

func TestBizActionStageAndDecline(t *testing.T) {
	h := bizAdminHost(t, phaseDenied, `{"email":"jo@example.com","name":"Corran & Daughters"}`)
	mm := recordMail(t)
	pv := map[string]string{"id": "6", "action": "stage"}
	if code, body := enqPost(t, "/admin/submissions/{id}/{action}", pv, owner, ""); code != http.StatusOK || body["status"] != "sent" {
		t.Errorf("stage = %d %v", code, body)
	}
	pv["action"] = "decline"
	for _, body := range []string{`{}`, `{"note":""}`, `{"note":"x","y":1}`} {
		if code, _ := enqPost(t, "/admin/submissions/{id}/{action}", pv, owner, body); code != http.StatusBadRequest {
			t.Errorf("body %q = %d, want 400", body, code)
		}
	}
	if len(h.dbCalls()) != 1 {
		t.Errorf("db calls = %d, want only the stage", len(h.dbCalls()))
	}
	if code, _ := enqPost(t, "/admin/submissions/{id}/{action}", pv, owner, `{"note":"Not a <i>business</i>"}`); code != http.StatusOK || len(mm.sent) != 1 {
		t.Fatalf("decline = %d, mail %d", code, len(mm.sent))
	}
	m := mm.sent[0]
	if m.To != "jo@example.com" || !strings.Contains(m.Text, "Corran & Daughters was not added: Not a <i>business</i>") || strings.Contains(m.HTML, "<i>") {
		t.Errorf("mail = %+v", m)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "business") || strings.Contains(l, "Corran") {
			t.Errorf("log holds text: %q", l)
		}
	}

	// A declined or published row matches no row: 409.
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBExec && strings.Contains(a["sql"].(string), "UPDATE lst_submissions") {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	pv["action"] = "stage"
	if code, _ := enqPost(t, "/admin/submissions/{id}/{action}", pv, owner, ""); code != http.StatusConflict {
		t.Errorf("stage of a closed row = %d, want 409", code)
	}
	pv["action"] = "purge"
	if code, _ := enqPost(t, "/admin/submissions/{id}/{action}", pv, owner, ""); code != http.StatusNotFound {
		t.Errorf("unknown action = %d, want 404", code)
	}
}

// Held posts read as labelled plain text: no raw key, no paragraph markup.
func TestBizAttrRowsLabelAndPlainText(t *testing.T) {
	rows := bizAttrRows(defaultSettings(), map[string]any{"company_name": "Tinsmith", "body": "<p>Line one</p><p>Line two</p>"})
	want := []map[string]string{{"label": "Body", "value": "Line one\n\nLine two"}, {"label": "Company name", "value": "Tinsmith"}}
	if len(rows) != len(want) {
		t.Fatalf("rows = %v", rows)
	}
	for i := range want {
		if rows[i]["label"] != want[i]["label"] || rows[i]["value"] != want[i]["value"] {
			t.Errorf("row %d = %v, want %v", i, rows[i], want[i])
		}
	}
	long := bizAttrRows(defaultSettings(), map[string]any{"body": "<p>" + strings.Repeat("x", 500) + "</p>"})
	if n := len([]rune(long[0]["value"])); n != maxFieldText {
		t.Errorf("long text has %d runes", n)
	}
}
