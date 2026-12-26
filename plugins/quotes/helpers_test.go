package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

// call is one recorded host call.
type call struct {
	fn   string
	sql  string
	args []any
}

// fakeHost fakes the host API. answer returns the single jsonb cell a db
// call yields (for db.exec it is ignored and rows_affected comes from
// affected, default 1).
type fakeHost struct {
	t     *testing.T
	calls []call
	// other records every non-db host call by name.
	other  []string
	answer func(c call) (string, error)
	// affected is the db.exec rows_affected; nil means 1.
	affected func(c call) int64
	// settings is the settings.get answer; "" fails the call.
	settings string
	// forms is the forms.list answer; "" fails the call.
	forms string
	// siteInfo is the site.info answer; "" fails it as phase_denied.
	siteInfo string
	// entity answers entities.get; nil fails it as unavailable.
	entity func(args map[string]any) (string, error)
	// list answers entities.list; nil fails it as unavailable. lists holds the
	// args of each call.
	list  func(args map[string]any) (string, error)
	lists []map[string]any
	// logs holds the message of each log call.
	logs []string
	// mails holds the arguments of each mail.send call; mailErr fails them.
	mails   []map[string]any
	mailErr error
	// fetch answers http.fetch with a cell like {"status":200,"body":"{}"}; nil
	// fails the call as unavailable. fetches holds the arguments of each call.
	fetch   func(args map[string]any) (string, error)
	fetches []map[string]any
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}"}
	orig := callHost
	resetMemo()
	t.Cleanup(func() { callHost = orig; resetMemo() })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		if ls, ok := args.(map[string]string); ok {
			a = map[string]any{"message": ls["message"]}
		}
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		c := call{fn, sql, ar}
		switch fn {
		case sdk.FnLog:
			msg, _ := a["message"].(string)
			h.logs = append(h.logs, msg)
			return nil
		case sdk.FnMailSend:
			h.other = append(h.other, fn)
			h.mails = append(h.mails, a)
			return h.mailErr
		case sdk.FnHTTPFetch:
			h.other = append(h.other, fn)
			h.fetches = append(h.fetches, a)
			if h.fetch == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.fetch(a)
			if err != nil {
				return err
			}
			return jsonInto(cell, out)
		case sdk.FnSettingsGet:
			h.other = append(h.other, fn)
			if h.settings == "" {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			return jsonInto(h.settings, out)
		case sdk.FnFormsList:
			h.other = append(h.other, fn)
			if h.forms == "" {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			return jsonInto(h.forms, out)
		case sdk.FnSiteInfo:
			h.other = append(h.other, fn)
			if h.siteInfo == "" {
				return &sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "not during a run"}
			}
			return jsonInto(h.siteInfo, out)
		case sdk.FnEntitiesGet:
			h.other = append(h.other, fn)
			if h.entity == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.entity(a)
			if err != nil {
				return err
			}
			return jsonInto(cell, out)
		case sdk.FnEntitiesList:
			h.other = append(h.other, fn)
			h.lists = append(h.lists, a)
			if h.list == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.list(a)
			if err != nil {
				return err
			}
			return jsonInto(cell, out)
		case sdk.FnDBQuery, sdk.FnDBExec:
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
				n := int64(1)
				if h.affected != nil {
					n = h.affected(c)
				}
				b, _ := json.Marshal(map[string]int64{"rows_affected": n})
				return jsonInto(string(b), out)
			}
			return jsonInto(`{"rows":[[`+cell+`]]}`, out)
		}
		t.Errorf("unexpected host call %q", fn)
		return errors.New("unexpected host call")
	}
	return h
}

// dbCalls returns the recorded db.query and db.exec calls.
func (h *fakeHost) dbCalls() []call { return h.calls }

// otherCalls counts the recorded non-db host calls named fn.
func (h *fakeHost) otherCalls(fn string) int {
	n := 0
	for _, f := range h.other {
		if f == fn {
			n++
		}
	}
	return n
}

// guardWords are refused by core's SQL guard anywhere in a statement.
var guardWords = map[string]bool{
	"public": true, "set_config": true, "current_setting": true, "copy": true,
	"information_schema": true, "session_user": true,
}

var guardWord = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// assertGuardWords fails when sql holds a word the host's SQL guard refuses.
func assertGuardWords(t *testing.T, sql string) {
	t.Helper()
	for _, w := range guardWord.FindAllString(strings.ToLower(sql), -1) {
		if guardWords[w] || strings.HasPrefix(w, "pg_") || strings.HasPrefix(w, "dblink") {
			t.Errorf("SQL holds the refused word %q: %.80q", w, sql)
		}
	}
}

func TestFakeHostRecordsDBCalls(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"n":1}`, nil }
	var got struct{ N int }
	if err := dbJSON("SELECT 1", &got, 7); err != nil || got.N != 1 {
		t.Fatalf("dbJSON = %+v, %v", got, err)
	}
	if n, err := dbExecN("DELETE FROM requests"); err != nil || n != 1 {
		t.Fatalf("dbExecN = %d, %v", n, err)
	}
	if c := h.dbCalls(); len(c) != 2 || c[0].args[0] != 7 {
		t.Fatalf("calls = %+v", c)
	}
	assertGuardWords(t, "SELECT 1")
}

func TestDecodeBodyRefusesBadInput(t *testing.T) {
	var v struct {
		A string `json:"a"`
	}
	if msg := decodeBody(sdk.HTTPRequest{Body: `{"a":"x"}`}, &v); msg != "" || v.A != "x" {
		t.Fatalf("good body: %q %+v", msg, v)
	}
	for name, body := range map[string]string{
		"unknown key":   `{"a":"x","b":1}`,
		"trailing data": `{"a":"x"} {}`,
		"too large":     `{"a":"` + strings.Repeat("x", maxBodyBytes) + `"}`,
	} {
		if msg := decodeBody(sdk.HTTPRequest{Body: body}, &v); msg != "bad request" {
			t.Errorf("%s: msg = %q", name, msg)
		}
	}
}

func TestPathID(t *testing.T) {
	if id, ok := pathID(sdk.HTTPRequest{PathValues: map[string]string{"id": "12"}}); !ok || id != 12 {
		t.Fatalf("12 -> %d %v", id, ok)
	}
	for _, s := range []string{"0", "-1", "x", ""} {
		if _, ok := pathID(sdk.HTTPRequest{PathValues: map[string]string{"id": s}}); ok {
			t.Errorf("pathID accepted %q", s)
		}
	}
}
