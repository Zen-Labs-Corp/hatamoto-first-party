package main

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// TestMain fixes the clock so the 2027 dates in the tests stay stable.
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
	// entities answers entities.list and entities.get; nil fails them as an
	// unavailable host. entityCalls records them.
	entities    func(fn string, args map[string]any) (string, error)
	entityCalls []call
	// claimCalls holds the entry sync claims; they are kept out of calls so a
	// test counts its own statements only.
	claimCalls []call
	// logs holds the message of each log call.
	logs []string
	// seal answers data.seal and data.open.
	seal *sealFake
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}", seal: &sealFake{}}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		c := call{fn, sql, ar}
		if fn == sdk.FnDBQuery || fn == sdk.FnDBExec {
			for i, v := range ar {
				// The real host binds a JSON array as its JSON text, which
				// Postgres rejects for ::text[]; pass an array literal string.
				if k := reflect.TypeOf(v); k != nil && (k.Kind() == reflect.Slice || k.Kind() == reflect.Array || k.Kind() == reflect.Map) {
					t.Errorf("db arg $%d is a Go %s; the host would send JSON text (use an array literal string)", i+1, k)
				}
			}
		}
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(h.settings, out)
		case sdk.FnLog:
			msg, _ := a["message"].(string)
			h.logs = append(h.logs, msg)
			return nil
		case sdk.FnDataSeal, sdk.FnDataOpen:
			_, err := h.seal.handle(fn, args, out)
			return err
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
			if strings.Contains(sql, "INSERT INTO sbk_meta") && strings.Contains(sql, "entries_synced_at") {
				h.claimCalls = append(h.claimCalls, c)
			} else {
				h.calls = append(h.calls, c)
			}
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

func TestIsLostRace(t *testing.T) {
	inv := func(msg string) error { return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: msg} }
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"cell taken", inv(`database: duplicate key value violates unique constraint "sbk_cells_owner_cell"`), true},
		{"booking cells", inv(`database: new row for relation "sbk_bookings" violates check constraint "sbk_bookings_all_cells"`), true},
		{"block cells", inv(`database: violates check constraint "sbk_blocks_all_cells"`), true},
		{"time off cells", inv(`database: violates check constraint "sbk_time_off_all_cells"`), true},
		{"hold cells", inv(`database: violates check constraint "sbk_holds_all_cells"`), true},
		{"hold token", inv(`database: violates unique constraint "sbk_holds_token_hash_key"`), true},
		{"ref collision", inv(`database: violates unique constraint "sbk_bookings_ref_key"`), true},
		{"other invalid", inv("database: syntax error"), false},
		{"timeout", &sdk.HostError{Code: sdk.ErrTimeout, Message: "sbk_cells_owner_cell"}, false},
		{"plain", errors.New("sbk_cells_owner_cell"), false},
		{"nil", nil, false},
	}
	for _, c := range cases {
		if got := isLostRace(c.err); got != c.want {
			t.Errorf("%s: isLostRace = %v, want %v", c.name, got, c.want)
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
	if n, err := dbExecN("DELETE FROM sbk_staff"); err != nil || n != 1 {
		t.Fatalf("dbExecN = %d, %v", n, err)
	}
	if c := h.dbCalls(); len(c) != 2 || c[0].args[0] != 7 {
		t.Fatalf("calls = %+v", c)
	}
	assertGuardWords(t, "SELECT 1")
}
