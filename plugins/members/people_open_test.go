package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const openSentinel = "SENTINEL-open-7c1"

func openEnv(t *testing.T) (*fakeHost, *model, int64) {
	t.Helper()
	h, m := site(t)
	h.settings = `{"directory_fields":[` +
		`{"key":"allergy","label":"Allergy","kind":"text","scope":"each_person","sensitive":true},` +
		`{"key":"school","label":"School","kind":"text","scope":"each_person","office_only":true},` +
		`{"key":"notes","label":"Notes","kind":"text","scope":"each_person","office_only":true,"sensitive":true}]}`
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Name: "Ada", Status: "active"})
	id, err := addPerson(1, "Sam", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := setPersonSealed(1, id, "medical", mustSeal(t, openSentinel, sealContext("person", id, "medical"))); err != nil {
		t.Fatal(err)
	}
	if err := setPersonSealed(1, id, "emergency", mustSeal(t, `{"name":"Kai","phone":"555"}`, sealContext("person", id, "emergency"))); err != nil {
		t.Fatal(err)
	}
	if err := saveAnswer(1, &id, "allergy", "", mustSeal(t, openSentinel+"-allergy", sealContext("person", id, "allergy"))); err != nil {
		t.Fatal(err)
	}
	return h, m, id
}

func mustSeal(t *testing.T, plain, ctx string) string {
	t.Helper()
	s, err := sealValue(plain, ctx)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func openCall(t *testing.T, view string, u *sdk.HTTPUser, body string) (int, map[string]any) {
	return adminCall(t, "POST", "/admin/members", nil, u, map[string][]string{"view": {view}}, body)
}

func TestSealedAccess(t *testing.T) {
	h, m, id := openEnv(t)
	calls := 0
	inner := h.db[sqlLoggedSealed]
	h.db[sqlLoggedSealed] = func(a []any) (string, int64, error) { calls++; return inner(a) }
	body := func(field string) string { return `{"id":` + itoa(id) + `,"field":"` + field + `"}` }

	code, res := openCall(t, "person_open", asOwner, body("medical"))
	if code != 200 || res["state"] != "open" || res["value"] != openSentinel {
		t.Fatalf("owner: %d %v", code, res)
	}
	if len(m.sealOpens) != 1 || m.sealOpens[0] != (sealOpenRow{UserID: "u-owner", PersonID: id, Field: "medical", Action: "open", At: m.sealOpens[0].At}) || m.sealOpens[0].At.IsZero() {
		t.Fatalf("seal_opens = %+v", m.sealOpens)
	}
	if _, res := openCall(t, "person_open", asOwner, body("emergency")); res["emergency"] == nil {
		t.Errorf("emergency = %v", res)
	}
	if _, res := openCall(t, "person_open", asOwner, body("allergy")); res["value"] != openSentinel+"-allergy" {
		t.Errorf("answer = %v", res)
	}
	opened, callsBefore := len(m.sealOpens), calls

	// Editors and others are refused before any database call.
	for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
		if code, _ := openCall(t, "person_open", u, body("medical")); code != 403 {
			t.Errorf("%v: %d", u, code)
		}
	}
	if len(m.sealOpens) != opened || calls != callsBefore {
		t.Errorf("a refused role reached the database: rows %d calls %d", len(m.sealOpens)-opened, calls-callsBefore)
	}

	// The owner may let editors in.
	h.settings = strings.Replace(h.settings, `{"directory_fields"`, `{"sensitive_roles":["owner","editor"],"directory_fields"`, 1)
	if code, res := openCall(t, "person_open", asEditor, body("medical")); code != 200 || res["value"] != openSentinel {
		t.Errorf("editor allowed: %d %v", code, res)
	}

	// Unknown person, bare field, a field that is not sensitive: nothing opened.
	before := len(m.sealOpens)
	if code, res := openCall(t, "person_open", asOwner, `{"id":999,"field":"medical"}`); code != 404 || strings.Contains(mustJSON(res), openSentinel) {
		t.Errorf("unknown person: %d %v", code, res)
	}
	if code, _ := openCall(t, "person_open", asOwner, body("school")); code != 400 {
		t.Errorf("plain field: %d", code)
	}
	if len(m.sealOpens) != before {
		t.Error("a refused open wrote a row")
	}

	// Sealing off on this host: the value cannot be opened.
	h.sealOff = true
	if _, res := openCall(t, "person_open", asOwner, body("medical")); res["state"] != "cannot_open" || res["value"] != nil {
		t.Errorf("sealing off: %v", res)
	}
	for _, l := range h.logs {
		if strings.Contains(l, openSentinel) || strings.Contains(l, "Kai") {
			t.Errorf("log holds a value: %q", l)
		}
	}
}

func TestPersonOpenIsNoStoreAndOwnerCannotCrossFields(t *testing.T) {
	_, _, id := openEnv(t)
	res, err := serve(sdk.HTTPRequest{Method: "POST", Path: "/admin/members", Pattern: "/admin/members", User: asOwner,
		Query: map[string][]string{"view": {"person_open"}}, Body: `{"id":` + itoa(id) + `,"field":"medical"}`,
		Headers: map[string]string{"content-type": "application/json"}})
	if err != nil || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("headers = %v %v", res.Headers, err)
	}
	if code, _ := openCall(t, "person_open", asOwner, `{"id":`+itoa(id)+`,"field":"medical","extra":1}`); code != 400 {
		t.Errorf("unknown key: %d", code)
	}
}

func TestPersonAnswersOfficeOnly(t *testing.T) {
	_, m, id := openEnv(t)
	body := func(key, v string) string { return `{"id":` + itoa(id) + `,"key":"` + key + `","value":"` + v + `"}` }
	if code, _ := openCall(t, "person_answers", asEditor, body("school", "North")); code != 200 {
		t.Fatalf("editor plain: %d", code)
	}
	var got *answerRow
	for _, a := range m.answers {
		if a.Key == "school" {
			got = a
		}
	}
	if got == nil || got.Value == nil || *got.Value != "North" {
		t.Fatalf("answers = %v", m.answers)
	}
	// A sensitive office answer is sealed, and an editor may not write it by default.
	if code, _ := openCall(t, "person_answers", asEditor, body("notes", "x")); code != 403 {
		t.Errorf("editor sensitive: %d", code)
	}
	if code, _ := openCall(t, "person_answers", asOwner, body("notes", openSentinel)); code != 200 {
		t.Fatalf("owner sensitive: %d", code)
	}
	for _, a := range m.answers {
		if a.Key == "notes" && (a.Value != nil || !strings.HasPrefix(a.Sealed, "S("+sealContext("person", id, "notes")+"):")) {
			t.Errorf("notes stored as %+v", a)
		}
	}
	// A question the person fills in is not the office's to answer, an unknown person is 404.
	if code, _ := openCall(t, "person_answers", asOwner, body("allergy", "x")); code != 400 {
		t.Errorf("not office only: %d", code)
	}
	if code, _ := openCall(t, "person_answers", asOwner, `{"id":999,"key":"school","value":"x"}`); code != 404 {
		t.Errorf("unknown person: %d", code)
	}
	if code, _ := openCall(t, "person_answers", asViewer, body("school", "x")); code != 403 {
		t.Errorf("viewer: %d", code)
	}
	// An empty value clears.
	if code, _ := openCall(t, "person_answers", asOwner, body("school", "")); code != 200 {
		t.Fatalf("clear: %d", code)
	}
	for _, a := range m.answers {
		if a.Key == "school" {
			t.Error("answer kept after clear")
		}
	}
}

func TestPersonOpenSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlLoggedSealed)
	assertGuardWords(t, sqlPersonOwner)
}
