package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func notePost(t *testing.T, kind, id string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/clients/{id}/"+kind, map[string]string{"id": id}, user, body)
}

func noteBody(text string) string {
	b, _ := json.Marshal(map[string]string{"body": text})
	return string(b)
}

func testBody(over map[string]any) string {
	m := map[string]any{"service_id": "cut", "tested_on": "2026-12-20", "product_line": "permanent", "result": "pass", "by_staff_id": 1, "notes": "ok"}
	for k, v := range over {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func TestNotesRefuseViewerAndNobody(t *testing.T) {
	h := newFakeHost(t)
	viewer := &sdk.HTTPUser{ID: "v", Role: "viewer"}
	for _, kind := range []string{"notes", "tests"} {
		for _, u := range []*sdk.HTTPUser{viewer, nil} {
			if code, _ := notePost(t, kind, "1", u, noteBody("x")); code != http.StatusForbidden {
				t.Errorf("%s as %v = %d, want 403", kind, u, code)
			}
		}
		if code, _ := notePost(t, kind, "abc", asOwner, `{}`); code != http.StatusNotFound {
			t.Errorf("%s with a bad id = %d, want 404", kind, code)
		}
	}
	if len(h.dbCalls()) != 0 || h.seal.sealedN != 0 {
		t.Error("a refused request did work")
	}
}

func TestNoteValidation(t *testing.T) {
	h := newFakeHost(t)
	for name, body := range map[string]string{
		"empty":       noteBody(""),
		"blank":       noteBody("  \n "),
		"2001 runes":  noteBody(strings.Repeat("é", 2001)),
		"control":     noteBody("a\x07b"),
		"unknown key": `{"body":"x","by":"me"}`,
		"not json":    `x`,
	} {
		if code, _ := notePost(t, "notes", "1", asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(h.dbCalls()) != 0 || h.seal.sealedN != 0 {
		t.Error("an invalid note was sealed or stored")
	}
}

func TestNoteSealFailureIs503AndStoresNothing(t *testing.T) {
	h := newFakeHost(t)
	h.seal.sealErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "no key"}
	code, body := notePost(t, "notes", "1", asOwner, noteBody("a private thing"))
	if code != http.StatusServiceUnavailable {
		t.Errorf("seal failure = %d, want 503", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("the note reached the database")
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "private") {
		t.Error("the reply carries the note")
	}
}

func TestNoteNeverReachesLogsRepliesOrAudit(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":3}`, nil }
	code, body := notePost(t, "notes", "7", asEditor, noteBody("Brennan spare key under the mat"))
	if code != http.StatusOK || body["id"] != float64(3) {
		t.Fatalf("add = %d %v", code, body)
	}
	c := h.dbCalls()
	if len(c) != 1 {
		t.Fatalf("%d db calls, want 1", len(c))
	}
	assertGuardWords(t, c[0].sql)
	if !strings.HasPrefix(c[0].args[1].(string), "fake-seal:") || strings.Contains(c[0].args[1].(string), "Brennan") {
		t.Errorf("stored text = %v", c[0].args[1])
	}
	for _, a := range c[0].args {
		if s, _ := a.(string); s == "Brennan spare key under the mat" {
			t.Error("plaintext in the statement arguments")
		}
	}
	if !strings.Contains(c[0].sql, "'note_add'") || c[0].args[2] != "editor" {
		t.Error("the audit word and role are not in the statement")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "Brennan") {
			t.Error("plaintext in a log line")
		}
	}
	if got := h.seal.opened; len(got) != 0 {
		t.Errorf("adding a note opened %v", got)
	}
	if sealedFor := h.seal.sealed[c[0].args[1].(string)]; sealedFor[0] != "client:7:note" {
		t.Errorf("sealed with context %q", sealedFor[0])
	}
}

func TestTestValidation(t *testing.T) {
	h := newFakeHost(t)
	for name, body := range map[string]string{
		"no service":      testBody(map[string]any{"service_id": nil}),
		"future date":     testBody(map[string]any{"tested_on": "2027-01-02"}),
		"too old":         testBody(map[string]any{"tested_on": "2024-12-31"}),
		"bad date":        testBody(map[string]any{"tested_on": "2026-02-30"}),
		"short date":      testBody(map[string]any{"tested_on": "2026-1-5"}),
		"bad result":      testBody(map[string]any{"result": "maybe"}),
		"long product":    testBody(map[string]any{"product_line": strings.Repeat("p", 101)}),
		"negative person": testBody(map[string]any{"by_staff_id": -1}),
		"long notes":      testBody(map[string]any{"notes": strings.Repeat("n", 2001)}),
		"unknown":         `{"service_id":"cut","tested_on":"2026-12-20","result":"pass","x":1}`,
	} {
		if code, _ := notePost(t, "tests", "1", asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(h.dbCalls()) != 0 || h.seal.sealedN != 0 {
		t.Error("an invalid record did work")
	}
}

func TestTestNotesSealedWithTestContextAndEmptyNotSealed(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"client":true,"service":true,"staff":true,"id":9}`, nil }
	if code, _ := notePost(t, "tests", "5", asOwner, testBody(nil)); code != http.StatusOK {
		t.Fatal(code)
	}
	sealed := h.dbCalls()[0].args[6].(string)
	if h.seal.sealed[sealed][0] != "client:5:test" {
		t.Errorf("context = %q", h.seal.sealed[sealed][0])
	}
	if code, _ := notePost(t, "tests", "5", asOwner, testBody(map[string]any{"notes": ""})); code != http.StatusOK {
		t.Fatal(code)
	}
	if got := h.dbCalls()[1].args[6]; got != "" || h.seal.sealedN != 1 {
		t.Errorf("empty notes stored %v after %d seals", got, h.seal.sealedN)
	}
}

func TestTestAddAnswers(t *testing.T) {
	for cell, want := range map[string]int{
		`{"client":false,"service":true,"staff":true,"id":null}`: http.StatusNotFound,
		`{"client":true,"service":false,"staff":true,"id":null}`: http.StatusBadRequest,
		`{"client":true,"service":true,"staff":false,"id":null}`: http.StatusBadRequest,
	} {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return cell, nil }
		if code, _ := notePost(t, "tests", "5", asOwner, testBody(nil)); code != want {
			t.Errorf("%s = %d, want %d", cell, code, want)
		}
	}
}
