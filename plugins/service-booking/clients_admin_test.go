package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func clientsGet(t *testing.T, user *sdk.HTTPUser, q string) (int, map[string]any) {
	t.Helper()
	return adminGet(t, "/admin/clients", user, map[string][]string{"q": {q}})
}

func TestClientsRoles(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	viewer := &sdk.HTTPUser{ID: "v", Role: "viewer"}
	for _, u := range []*sdk.HTTPUser{viewer, nil} {
		if code, _ := clientsGet(t, u, ""); code != http.StatusForbidden {
			t.Errorf("list as %v = %d, want 403", u, code)
		}
		if code, _ := adminRequestPath(t, "/admin/clients/{id}", "1", u); code != http.StatusForbidden {
			t.Errorf("record as %v = %d, want 403", u, code)
		}
	}
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		if code, _ := clientsGet(t, u, ""); code != http.StatusOK {
			t.Errorf("list as %s = %d, want 200", u.Role, code)
		}
	}
	if len(h.dbCalls()) != 2 {
		t.Errorf("%d db calls, want 2", len(h.dbCalls()))
	}
}

func adminRequestPath(t *testing.T, pattern, id string, u *sdk.HTTPUser) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, PathValues: map[string]string{"id": id}, User: u})
}

func TestClientsSearchValidation(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	for name, q := range map[string]string{
		"101 runes":       strings.Repeat("é", 101),
		"invalid utf-8":   "ab\xffcd",
		"control":         "ana\x00",
		"control newline": "a\nb",
	} {
		if code, _ := clientsGet(t, asOwner, q); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("an invalid search reached the database")
	}
	if code, _ := clientsGet(t, asOwner, strings.Repeat("é", 100)); code != http.StatusOK {
		t.Error("100 runes must pass")
	}
}

func TestClientsSearchEscapesAndNeverOpens(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	clientsGet(t, asOwner, `100%_off\`)
	clientsGet(t, asOwner, `  `)
	c := h.dbCalls()
	if c[0].args[0] != `%100\%\_off\\%` {
		t.Errorf("pattern = %q", c[0].args[0])
	}
	if c[1].args[0] != "" {
		t.Errorf("empty search pattern = %q, want empty", c[1].args[0])
	}
	assertGuardWords(t, c[0].sql)
	if h.seal.openCalls() != 0 {
		t.Error("the list opened a sealed value")
	}
}

func TestClientsMoreAndEmpty(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `null`, nil }
	_, body := clientsGet(t, asOwner, "")
	if rows, ok := body["clients"].([]any); !ok || len(rows) != 0 || body["more"] != false {
		t.Errorf("empty = %v", body)
	}
	row := `{"id":1,"name":"A","email":"","phone":"","no_show_count":0,"last_visit_at":null,"visits":0}`
	h.answer = func(call) (string, error) { return "[" + strings.Repeat(row+",", 50) + row + "]", nil }
	_, body = clientsGet(t, asOwner, "")
	if rows := body["clients"].([]any); len(rows) != 50 || body["more"] != true {
		t.Errorf("%d rows, more = %v, want 50 and true", len(rows), body["more"])
	}
}

func TestClientRecordNeverRepeatsSealedText(t *testing.T) {
	h := newFakeHost(t)
	sealed, _ := sealClient(4, sealNote, "keeps a spare key")
	h.answer = func(call) (string, error) {
		return `{"client":{"id":4,"name":"Ana"},"history":null,"notes":[{"id":1,"created_at":"2027-01-01T10:00:00+00:00","by_role":"owner","sealed":"` + sealed + `"},` +
			`{"id":2,"created_at":"2027-01-01T09:00:00+00:00","by_role":"owner","sealed":"fake-seal:00000000000000000000000000000000000000ff"}],"tests":[]}`, nil
	}
	code, body := adminRequestPath(t, "/admin/clients/{id}", "4", asEditor)
	if code != http.StatusOK {
		t.Fatalf("record = %d %v", code, body)
	}
	notes := body["notes"].([]any)
	first, second := notes[0].(map[string]any), notes[1].(map[string]any)
	if first["body"] != "keeps a spare key" || first["unavailable"] != nil || second["unavailable"] != true || second["body"] != "" {
		t.Errorf("notes = %v", notes)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "fake-seal:") {
		t.Error("the sealed text is in the reply")
	}
	if got := h.seal.opened; len(got) != 2 || got[0] != "client:4:note" {
		t.Errorf("open contexts = %v", got)
	}
}

func TestClientRecordUnknownOrBadID(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `null`, nil }
	if code, _ := adminRequestPath(t, "/admin/clients/{id}", "9", asOwner); code != http.StatusNotFound {
		t.Errorf("missing = %d, want 404", code)
	}
	if code, _ := adminRequestPath(t, "/admin/clients/{id}", "zero", asOwner); code != http.StatusNotFound {
		t.Errorf("bad id = %d, want 404", code)
	}
}
