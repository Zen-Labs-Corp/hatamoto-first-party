package main

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// TestMain fixes the clock so time-dependent assertions are stable.
func TestMain(m *testing.M) {
	now = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) }
	os.Exit(m.Run())
}

func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

// call is one recorded host call.
type call struct {
	fn   string
	sql  string
	args []any
}

// fakeHost fakes the host API. answer returns the single jsonb cell a db
// call yields (for db.exec it is ignored and rows_affected is 1). settings is
// the settings.get answer.
type fakeHost struct {
	t        *testing.T
	calls    []call
	answer   func(c call) (string, error)
	settings string
	// settingsErr, when set, fails settings.get.
	settingsErr error
	// entities answers entities.list and entities.get; nil fails them as an
	// unavailable host. entityCalls records them.
	entities    func(fn string, args map[string]any) (string, error)
	entityCalls []call
	// kvCalls records kv.get and kv.set calls.
	kvCalls []call
	// kv is the key-value store kv.get and kv.set answer from.
	kv map[string]json.RawMessage
	// logs holds the message of each log call.
	logs []string
	// kvSets holds the key of each kv.set call.
	kvSets []string
	// fetch answers http.fetch; nil fails the test: only the geocode drain
	// may fetch.
	fetch func(args map[string]any) (map[string]any, error)
	// siteInfo, when set, is the site.info answer (JSON); empty fails the test.
	siteInfo string
	// siteInfoErr makes site.info fail as unavailable.
	siteInfoErr bool
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}", kv: map[string]json.RawMessage{}}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		c := call{fn, sql, ar}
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
		case sdk.FnKVGet:
			h.kvCalls = append(h.kvCalls, call{fn: fn})
			key, _ := a["key"].(string)
			v, ok := h.kv[key]
			if !ok {
				return jsonInto(`{"found":false}`, out)
			}
			return jsonInto(`{"found":true,"value":`+string(v)+`}`, out)
		case sdk.FnKVSet:
			h.kvCalls = append(h.kvCalls, call{fn: fn})
			key, _ := a["key"].(string)
			h.kvSets = append(h.kvSets, key)
			raw, err := json.Marshal(a["value"])
			if err != nil {
				return err
			}
			h.kv[key] = raw
			return nil
		case sdk.FnKVDelete:
			key, _ := a["key"].(string)
			delete(h.kv, key)
			return nil
		case sdk.FnHTTPFetch:
			if h.fetch == nil {
				t.Errorf("unexpected http.fetch")
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unexpected fetch"}
			}
			res, err := h.fetch(a)
			if err != nil {
				return err
			}
			raw, _ := json.Marshal(res)
			return jsonInto(string(raw), out)
		case sdk.FnSiteInfo:
			if h.siteInfoErr {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			if h.siteInfo == "" {
				t.Errorf("unexpected host call %q", fn)
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unexpected call " + fn}
			}
			return jsonInto(h.siteInfo, out)
		case sdk.FnEntitiesList, sdk.FnEntitiesGet:
			h.entityCalls = append(h.entityCalls, call{fn: fn})
			if h.entities == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.entities(fn, a)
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
				return jsonInto(`{"rows_affected":1}`, out)
			}
			return jsonInto(`{"rows":[[`+cell+`]]}`, out)
		}
		// Any other function (a site.info read, an entity write) fails the test.
		t.Errorf("unexpected host call %q", fn)
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unexpected call " + fn}
	}
	return h
}

// dbCalls returns the recorded db.query and db.exec calls.
func (h *fakeHost) dbCalls() []call { return h.calls }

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

func TestHostErrorHelpers(t *testing.T) {
	nf := &sdk.HostError{Code: sdk.ErrNotFound, Message: "x"}
	inv := &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "x"}
	if !isNotFound(nf) || isNotFound(inv) || isNotFound(errors.New("x")) || isNotFound(nil) {
		t.Error("isNotFound")
	}
	if !isInvalid(inv) || isInvalid(nf) || isInvalid(nil) {
		t.Error("isInvalid")
	}
}

func TestKVRoundTrip(t *testing.T) {
	newFakeHost(t)
	var got struct{ Cursor string }
	if found, err := kvGet("k", &got); found || err != nil {
		t.Fatalf("unset key: found %v err %v", found, err)
	}
	if err := kvSet("k", map[string]string{"Cursor": "c1"}); err != nil {
		t.Fatal(err)
	}
	if found, err := kvGet("k", &got); !found || err != nil || got.Cursor != "c1" {
		t.Fatalf("found %v err %v got %+v", found, err, got)
	}
}
