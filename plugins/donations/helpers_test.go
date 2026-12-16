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
// call yields (for db.exec it is ignored and rows_affected is 1). settings is
// the settings.get answer.
type fakeHost struct {
	t        *testing.T
	calls    []call
	answer   func(c call) (string, error)
	settings string
	// entities answers entities.list and entities.get; nil fails them as an
	// unavailable host. entityCalls records them.
	entities    func(fn string, args map[string]any) (string, error)
	entityCalls []call
	// kv holds the stored values as JSON; kvTTL the ttl of each key.
	kv    map[string]json.RawMessage
	kvTTL map[string]int
	// mails records each mail.send; a non-nil mailErr fails them.
	mails   []map[string]any
	mailErr error
	// siteInfo is the site.info answer; "" fails it as phase_denied.
	siteInfo string
	// logs holds the message of each log call.
	logs []string
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}", kv: map[string]json.RawMessage{}, kvTTL: map[string]int{}}
	statsCache = map[string]statsEntry{}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		c := call{fn, sql, ar}
		key, _ := a["key"].(string)
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(h.settings, out)
		case sdk.FnLog:
			msg, _ := a["message"].(string)
			h.logs = append(h.logs, msg)
			return nil
		case sdk.FnKVGet:
			v, ok := h.kv[key]
			if !ok {
				return jsonInto(`{"found":false}`, out)
			}
			return json.Unmarshal([]byte(`{"found":true,"value":`+string(v)+`}`), out)
		case sdk.FnKVSet:
			raw, err := json.Marshal(a["value"])
			if err != nil {
				return err
			}
			h.kv[key] = raw
			ttl, _ := a["ttl_seconds"].(int)
			h.kvTTL[key] = ttl
			return nil
		case sdk.FnKVDelete:
			delete(h.kv, key)
			delete(h.kvTTL, key)
			return nil
		case sdk.FnMailSend:
			if h.mailErr != nil {
				return h.mailErr
			}
			h.mails = append(h.mails, a)
			return nil
		case sdk.FnSiteInfo:
			if h.siteInfo == "" {
				return &sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "outside a run"}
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
		t.Errorf("unexpected host call %q", fn)
		return nil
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

func TestFakeHostRecordsDBCalls(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"n":1}`, nil }
	var got struct{ N int }
	if err := dbJSON("SELECT 1", &got, 7); err != nil || got.N != 1 {
		t.Fatalf("dbJSON = %+v, %v", got, err)
	}
	if n, err := dbExecN("DELETE FROM gifts"); err != nil || n != 1 {
		t.Fatalf("dbExecN = %d, %v", n, err)
	}
	if c := h.dbCalls(); len(c) != 2 || c[0].args[0] != 7 {
		t.Fatalf("calls = %+v", c)
	}
	assertGuardWords(t, "SELECT 1")
}

func TestFakeHostKVAndMail(t *testing.T) {
	h := newFakeHost(t)
	if err := callHost(sdk.FnKVSet, map[string]any{"key": "k", "value": 3, "ttl_seconds": 120}, nil); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Found bool `json:"found"`
		Value int  `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": "k"}, &got); err != nil || !got.Found || got.Value != 3 || h.kvTTL["k"] != 120 {
		t.Fatalf("kv.get = %+v, %v, ttl %d", got, err, h.kvTTL["k"])
	}
	_ = callHost(sdk.FnKVDelete, map[string]any{"key": "k"}, nil)
	if _, ok := h.kv["k"]; ok {
		t.Fatal("kv.delete kept the key")
	}
	h.mailErr = errors.New("down")
	if err := callHost(sdk.FnMailSend, map[string]any{"to": []string{"a@b.c"}}, nil); err == nil || len(h.mails) != 0 {
		t.Fatalf("mail.send with mailErr: %v, %d mails", err, len(h.mails))
	}
	if hostCode(errors.New("x")) != "error" || hostCode(&sdk.HostError{Code: sdk.ErrTimeout}) != string(sdk.ErrTimeout) {
		t.Error("hostCode")
	}
}
