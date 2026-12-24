package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// TestMain pins the clock.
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

// fakeHost fakes the host API. answer returns the single jsonb cell a db call
// yields (for db.exec rows_affected is 1). settings is the settings.get answer.
type fakeHost struct {
	t *testing.T
	// serial makes every host call hold mu, so parallel requests can share the
	// fake. It stays off otherwise: some answers call back into the host.
	serial   bool
	mu       sync.Mutex
	calls    []call // db calls
	answer   func(c call) (string, error)
	settings string
	// zone is the site.info time zone; empty refuses the call as an older host does.
	zone string
	// entities answers entities.get; nil fails it as an unavailable host.
	entities    func(args map[string]any) (string, error)
	entityCalls int
	// list answers entities.list; nil fails it as an unavailable host.
	list      func(args map[string]any) (string, error)
	listCalls int
	listArgs  []map[string]any
	// fetch answers http.fetch with the host's {"status","body"} cell; nil fails
	// it as an unavailable host. fetches records every call's arguments.
	fetch   func(args map[string]any) (string, error)
	fetches []map[string]any
	// variants answers the variant table reads (sqlVariantsFor, sqlVariantsMany);
	// nil answers null, so products keep their entry variants. They are
	// recorded in variantCalls, not in calls.
	variants     func(c call) (string, error)
	variantCalls []call
	mails        []map[string]any // the arguments of each mail.send call
	logs         []string         // the message of each log call
	// emits records each events.emit call; emitErr, when set, answers it
	// with the returned error instead of {"stored":true}.
	emits   []sdk.EventEmitArgs
	emitErr func(sdk.EventEmitArgs) error
	// visitor answers access.visitor with a raw JSON result; nil is a host
	// without a provider or grant (the call fails, the visitor is public).
	visitor func() (string, error)
}

// statements counts the db calls that ran sql.
func (h *fakeHost) statements(sql string) int {
	n := 0
	for _, c := range h.calls {
		if c.sql == sql {
			n++
		}
	}
	return n
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}"}
	orig := callHost
	resetMembersCache()
	resetViewCache()
	t.Cleanup(func() { callHost = orig; resetMembersCache(); resetViewCache() })
	callHost = func(fn string, args, out any) error {
		if h.serial {
			h.mu.Lock()
			defer h.mu.Unlock()
		}
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(h.settings, out)
		case sdk.FnSiteInfo:
			if h.zone == "" {
				return &sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "not available"}
			}
			return jsonInto(`{"title":"Shop","time_zone":"`+h.zone+`"}`, out)
		case sdk.FnLog:
			msg, _ := a["message"].(string)
			h.logs = append(h.logs, msg)
			return nil
		case sdk.FnEntitiesGet:
			h.entityCalls++
			if h.entities == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.entities(a)
			if err != nil {
				return err
			}
			return jsonInto(cell, out)
		case sdk.FnEntitiesList:
			h.listCalls++
			h.listArgs = append(h.listArgs, a)
			if h.list == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.list(a)
			if err != nil {
				return err
			}
			return jsonInto(cell, out)
		case sdk.FnHTTPFetch:
			h.fetches = append(h.fetches, a)
			if h.fetch == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.fetch(a)
			if err != nil {
				return err
			}
			return jsonInto(cell, out)
		case sdk.FnEventsEmit:
			e, _ := args.(sdk.EventEmitArgs)
			if h.emitErr != nil {
				if err := h.emitErr(e); err != nil {
					return err
				}
			}
			h.emits = append(h.emits, e)
			return jsonInto(`{"stored":true}`, out)
		case sdk.FnAccessVisitor:
			if h.visitor == nil {
				return &sdk.HostError{Code: sdk.ErrCapabilityDenied, Message: "capability_denied"}
			}
			raw, err := h.visitor()
			if err != nil {
				return err
			}
			return jsonInto(raw, out)
		case sdk.FnMailSend:
			h.mails = append(h.mails, a)
			return nil
		case sdk.FnDBQuery, sdk.FnDBExec:
			// The host refuses a db request over 1 MiB and a result over 2 MiB.
			if raw, _ := json.Marshal(a); len(raw) > 1<<20 {
				t.Errorf("db request of %d bytes, the host allows 1 MiB", len(raw))
			}
			if sql == sqlVariantsFor || sql == sqlVariantsMany {
				c := call{fn, sql, ar}
				h.variantCalls = append(h.variantCalls, c)
				cell := "null"
				if h.variants != nil {
					var err error
					if cell, err = h.variants(c); err != nil {
						return err
					}
				}
				if len(cell) > 2<<20 {
					t.Errorf("db result of %d bytes, the host allows 2 MiB", len(cell))
				}
				return jsonInto(`{"rows":[[`+cell+`]]}`, out)
			}
			h.calls = append(h.calls, call{fn, sql, ar})
			cell := "null"
			if h.answer != nil {
				var err error
				if cell, err = h.answer(call{fn, sql, ar}); err != nil {
					return err
				}
			}
			if len(cell) > 2<<20 {
				t.Errorf("db result of %d bytes, the host allows 2 MiB", len(cell))
			}
			if out == nil {
				return nil
			}
			if fn == sdk.FnDBExec {
				if cell == "null" {
					cell = `{"rows_affected":1}`
				}
				return jsonInto(cell, out)
			}
			return jsonInto(`{"rows":[[`+cell+`]]}`, out)
		}
		t.Errorf("unexpected host call %q", fn)
		return nil
	}
	return h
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

// productFixtures returns n published product entries: ids p001.., price 14,
// every second one with two variants.
func productFixtures(n int) []string {
	out := make([]string, n)
	for i := range out {
		id := fmt.Sprintf("p%03d", i+1)
		variants := ""
		if i%2 == 1 {
			variants = `,"variants":[{"key":"a","label":"A"},{"key":"b","label":"B","price":16}]`
		}
		out[i] = fmt.Sprintf(`{"id":%q,"schema_slug":"product","slug":"item-%d","name":"Item %d","status":"published",`+
			`"path":"/products/item-%d","url":"https://example.test/products/item-%d","terms":[],"attributes":{"price":14%s}}`,
			id, i+1, i+1, i+1, i+1, variants)
	}
	return out
}

// pagedList answers entities.list from items: the cursor is the offset of the
// next item, the page size is the limit argument capped at page.
func pagedList(items []string, page int) func(args map[string]any) (string, error) {
	return func(args map[string]any) (string, error) {
		limit, _ := args["limit"].(int)
		limit = min(limit, page)
		start := 0
		if c, ok := args["cursor"].(string); ok {
			fmt.Sscanf(c, "%d", &start)
		}
		end := min(start+limit, len(items))
		next := "null"
		if end < len(items) {
			next = fmt.Sprintf("%q", fmt.Sprint(end))
		}
		return `{"items":[` + strings.Join(items[start:end], ",") + `],"next_cursor":` + next + `}`, nil
	}
}
