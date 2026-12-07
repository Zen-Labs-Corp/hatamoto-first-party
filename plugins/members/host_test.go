package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// dbHandler answers one db call: the single jsonb cell a db.query yields, the
// rows_affected of a db.exec, or an error.
type dbHandler func(args []any) (cell string, n int64, err error)

// call is one recorded host call, its arguments as the host would see them
// (a JSON round trip).
type call struct {
	fn   string
	sql  string
	args []any
	raw  map[string]any
}

// fakeHost fakes the host API. db.query and db.exec are answered by the
// handler keyed by the exact SQL text; an unknown statement fails the test.
type fakeHost struct {
	t        *testing.T
	calls    []call // every host call
	db       map[string]dbHandler
	settings string
	kv       map[string]any
	kvTTL    map[string]int
	mails    []map[string]any
	logs     []string
	entities []map[string]any
	hostErr  map[string]error // fails every call of that function
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{
		t: t, settings: "{}", db: map[string]dbHandler{},
		kv: map[string]any{}, kvTTL: map[string]int{}, hostErr: map[string]error{},
	}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = h.handle
	return h
}

func (h *fakeHost) handle(fn string, args, out any) error {
	var a map[string]any
	b, _ := json.Marshal(args)
	_ = json.Unmarshal(b, &a)
	sql, _ := a["sql"].(string)
	ar, _ := a["args"].([]any)
	h.calls = append(h.calls, call{fn: fn, sql: sql, args: ar, raw: a})
	if err := h.hostErr[fn]; err != nil {
		return err
	}
	switch fn {
	case sdk.FnSettingsGet:
		return jsonInto(h.settings, out)
	case sdk.FnLog:
		msg, _ := a["message"].(string)
		h.logs = append(h.logs, msg)
		return nil
	case sdk.FnMailSend:
		h.mails = append(h.mails, a)
		return nil
	case sdk.FnKVGet:
		v, ok := h.kv[a["key"].(string)]
		vb, _ := json.Marshal(v)
		return jsonInto(fmt.Sprintf(`{"found":%v,"value":%s}`, ok, vb), out)
	case sdk.FnKVSet:
		key := a["key"].(string)
		h.kv[key] = a["value"]
		ttl, _ := a["ttl_seconds"].(float64)
		h.kvTTL[key] = int(ttl)
		return nil
	case sdk.FnKVDelete:
		delete(h.kv, a["key"].(string))
		return nil
	case sdk.FnEntitiesGet:
		for _, e := range h.entities {
			if p, ok := a["path"].(string); ok && e["path"] == p {
				return jsonInto(mustJSON(e), out)
			}
			if id, ok := a["id"].(string); ok && e["id"] == id {
				return jsonInto(mustJSON(e), out)
			}
		}
		return &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entry"}
	case sdk.FnDBQuery, sdk.FnDBExec:
		assertGuardWords(h.t, sql)
		fnHandler, ok := h.db[sql]
		if !ok {
			h.t.Errorf("unexpected SQL: %.120q", sql)
			return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "unexpected SQL"}
		}
		cell, n, err := fnHandler(ar)
		if err != nil {
			return err
		}
		if out == nil {
			return nil
		}
		if fn == sdk.FnDBExec {
			return jsonInto(fmt.Sprintf(`{"rows_affected":%d}`, n), out)
		}
		return jsonInto(`{"rows":[[`+cell+`]]}`, out)
	}
	h.t.Errorf("unexpected host call %q", fn)
	return nil
}

func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// callsOf returns the recorded calls of one host function.
func (h *fakeHost) callsOf(fn string) []call {
	var out []call
	for _, c := range h.calls {
		if c.fn == fn {
			out = append(out, c)
		}
	}
	return out
}

// dbCalls returns the recorded db.query and db.exec calls.
func (h *fakeHost) dbCalls() []call {
	return append(h.callsOf(sdk.FnDBQuery), h.callsOf(sdk.FnDBExec)...)
}

// useClock fixes the plugin clock and returns a pointer the test may advance.
func useClock(t *testing.T, start time.Time) *time.Time {
	t.Helper()
	cur := start
	orig := now
	now = func() time.Time { return cur }
	t.Cleanup(func() { now = orig })
	return &cur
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
