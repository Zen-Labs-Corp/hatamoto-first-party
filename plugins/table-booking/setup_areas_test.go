package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestAreaInsertOnlineDefault(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":2}`, nil }
	if code, body := postKind(t, "areas", `{"name":"Terrace","code":"terrace"}`); code != 200 || body["id"] != 2.0 {
		t.Fatalf("insert = %d %v", code, body)
	}
	c := h.calls[0]
	if !strings.HasPrefix(c.sql, "WITH r AS (INSERT INTO tb_areas") || !reflect.DeepEqual(c.args, []any{"Terrace", "terrace", true}) {
		t.Errorf("call = %.60q %#v", c.sql, c.args)
	}
	assertGuardWords(t, c.sql)
}

func TestAreaUpdate(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":5}`, nil }
	if code, _ := postKind(t, "areas", `{"id":5,"name":"Bar","code":"bar-1","online":false}`); code != 200 {
		t.Fatalf("update = %d", code)
	}
	c := h.calls[0]
	if !strings.Contains(c.sql, "UPDATE tb_areas") || !strings.Contains(c.sql, "WHERE id = $1") || !reflect.DeepEqual(c.args, []any{int64(5), "Bar", "bar-1", false}) {
		t.Errorf("call = %.80q %#v", c.sql, c.args)
	}
	assertGuardWords(t, c.sql)
}

func TestAreaInvalid(t *testing.T) {
	h := newFakeHost(t)
	codeMsg := "the code is 1 to 40 lowercase letters, digits or dashes"
	nameMsg := "the name is 1 to 60 characters"
	for name, tc := range map[string]struct{ body, msg string }{
		"empty name":  {`{"name":"","code":"a"}`, nameMsg},
		"long name":   {`{"name":"` + strings.Repeat("x", 61) + `","code":"a"}`, nameMsg},
		"empty code":  {`{"name":"A","code":""}`, codeMsg},
		"upper code":  {`{"name":"A","code":"Ab"}`, codeMsg},
		"space code":  {`{"name":"A","code":"a b"}`, codeMsg},
		"long code":   {`{"name":"A","code":"` + strings.Repeat("a", 41) + `"}`, codeMsg},
		"negative id": {`{"id":-3,"name":"A","code":"a"}`, "bad request"},
		"unknown key": {`{"name":"A","code":"a","seats":4}`, "bad request"},
	} {
		code, body := postKind(t, "areas", tc.body)
		if code != http.StatusBadRequest || body["error"] != tc.msg {
			t.Errorf("%s: %d %v, want 400 %q", name, code, body, tc.msg)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls for invalid bodies: %d", len(h.calls))
	}
}

func TestAreaDuplicates(t *testing.T) {
	h := newFakeHost(t)
	for constraint, msg := range map[string]string{
		"tb_areas_name_key": "that area name is already used",
		"tb_areas_code_key": "that area code is already used",
	} {
		h.answer = func(call) (string, error) {
			return "", dbErr(`duplicate key value violates unique constraint "` + constraint + `"`)
		}
		if code, body := postKind(t, "areas", `{"name":"A","code":"a"}`); code != http.StatusConflict || body["error"] != msg {
			t.Errorf("%s: %d %v", constraint, code, body)
		}
	}
}
