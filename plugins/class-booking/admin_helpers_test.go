package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var (
	asOwner  = &sdk.HTTPUser{ID: "u-owner", Role: "owner"}
	asEditor = &sdk.HTTPUser{ID: "u-editor", Role: "editor"}
	asViewer = &sdk.HTTPUser{ID: "u-viewer", Role: "viewer"}
)

func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

// call is one recorded host call.
type call struct {
	fn   string
	sql  string
	args []any
}

// fakeHost fakes the host API for tests that need no database. answer returns
// the single jsonb cell a db call yields (db.exec reports one row changed).
// settings is the settings.get answer; entities answers entities.get and
// entities.list.
type fakeHost struct {
	t        *testing.T
	calls    []call
	answer   func(c call) (string, error)
	settings string
	// settingsErr, when set, is what settings.get fails with.
	settingsErr error
	entities    func(fn string, args map[string]any) (string, error)
	logs        []string
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}"}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		switch fn {
		case sdk.FnSettingsGet:
			if h.settingsErr != nil {
				return h.settingsErr
			}
			return jsonInto(h.settings, out)
		case sdk.FnLog:
			msg, _ := a["message"].(string)
			h.logs = append(h.logs, msg)
			return nil
		case sdk.FnEntitiesList, sdk.FnEntitiesGet:
			if h.entities == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.entities(fn, a)
			if err != nil {
				return err
			}
			return jsonInto(cell, out)
		case sdk.FnDBQuery, sdk.FnDBExec:
			c := call{fn, sql, ar}
			h.calls = append(h.calls, c)
			cell := "null"
			if h.answer != nil {
				var err error
				if cell, err = h.answer(c); err != nil {
					return err
				}
			}
			if out == nil {
				return nil
			}
			if fn == sdk.FnDBExec {
				return jsonInto(`{"rows_affected":1}`, out)
			}
			return jsonInto(`{"rows":[[`+cell+`]]}`, out)
		}
		t.Errorf("unexpected host call %q", fn)
		return nil
	}
	return h
}

// adminRequest runs one admin request through serve and decodes the JSON body.
func adminRequest(t *testing.T, r sdk.HTTPRequest) (int, map[string]any) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if strings.HasPrefix(res.Headers["Content-Type"], "application/json") {
		if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
			t.Fatalf("%s %s: body %q: %v", r.Method, r.Pattern, res.Body, err)
		}
	}
	return res.Status, body
}

func adminGet(t *testing.T, pattern string, pathValues map[string]string, user *sdk.HTTPUser, query map[string][]string) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, PathValues: pathValues, User: user, Query: query})
}

func adminPost(t *testing.T, pattern string, pathValues map[string]string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodPost, Path: pattern, Pattern: pattern, PathValues: pathValues, User: user, Body: body})
}

// guardWords are refused by core's SQL guard anywhere in a statement.
var guardWords = map[string]bool{
	"public": true, "set_config": true, "current_setting": true, "copy": true,
	"information_schema": true, "session_user": true,
}

// assertGuardWords fails when sql holds a word the host's SQL guard refuses.
func assertGuardWords(t *testing.T, sql string) {
	t.Helper()
	for _, w := range sqlWord.FindAllString(strings.ToLower(sql), -1) {
		if guardWords[w] || strings.HasPrefix(w, "pg_") || strings.HasPrefix(w, "dblink") {
			t.Errorf("SQL holds the refused word %q: %.80q", w, sql)
		}
	}
}
