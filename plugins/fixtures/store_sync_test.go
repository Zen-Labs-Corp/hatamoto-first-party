package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var guardBanned = regexp.MustCompile(`(?i)\b(public|copy|set_config|current_setting|information_schema)\b|\bpg_`)

// assertGuard checks the host SQL guard rules: one statement of an allowed
// kind and none of the banned words.
func assertGuard(t *testing.T, sql string) {
	t.Helper()
	trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sql), ";"))
	if strings.Contains(trimmed, ";") {
		t.Errorf("more than one statement: %s", sql)
	}
	if !regexp.MustCompile(`^(?i)(SELECT|INSERT|UPDATE|DELETE|WITH)\b`).MatchString(trimmed) {
		t.Errorf("statement kind not allowed: %s", sql)
	}
	if m := guardBanned.FindString(trimmed); m != "" {
		t.Errorf("banned word %q in: %s", m, sql)
	}
}

func queryCells(cells ...string) func(fn, sql string, out any) error {
	return func(fn, sql string, out any) error {
		if fn != sdk.FnDBQuery {
			return nil
		}
		rows := [][]json.RawMessage{}
		for _, c := range cells {
			rows = append(rows, []json.RawMessage{json.RawMessage(c)})
		}
		b, _ := json.Marshal(map[string]any{"rows": rows})
		return json.Unmarshal(b, out)
	}
}

func TestStoreSyncOneStatementPerCall(t *testing.T) {
	calls := fakeHost(func(fn, sql string, out any) error {
		if fn == sdk.FnDBQuery {
			return queryCells(`true`)(fn, sql, out)
		}
		return nil
	})
	var st sqlStore
	_ = st.markTrying(1)
	_, _ = st.held("e1")
	_ = st.recordCreated(1, "e1", 2)
	_ = st.removeRow(1)
	_ = st.release([]int64{1, 2})
	_ = st.failRow(1, "invalid_argument")
	_ = st.release(nil)
	got := dbCalls(*calls)
	if len(got) != 6 {
		t.Fatalf("%d db calls, want 6 (release of nothing makes none)", len(got))
	}
	for _, c := range got {
		assertGuard(t, c.args["sql"].(string))
	}
	if a := got[2].args["args"].([]any); a[0] != float64(1) || a[1] != "e1" || a[2] != float64(2) {
		t.Fatalf("recordCreated args %v", a)
	}
	if !strings.Contains(got[2].args["sql"].(string), "WHEN sync = 'delete' THEN 'delete'") {
		t.Fatal("recordCreated must not undo a delete mark")
	}
	if a := got[4].args["args"].([]any); a[0] != "[1,2]" {
		t.Fatalf("release args %v", a)
	}
}

func TestStoreSyncMarkSynced(t *testing.T) {
	affected := int64(1)
	calls := fakeHost(func(fn, sql string, out any) error {
		if fn == sdk.FnDBExec && out != nil {
			return json.Unmarshal([]byte(`{"rows_affected":`+string(rune('0'+affected))+`}`), out)
		}
		return nil
	})
	var st sqlStore
	if err := st.markSynced(7, 3); err != nil || len(dbCalls(*calls)) != 1 {
		t.Fatalf("unchanged version: %d calls, %v", len(dbCalls(*calls)), err)
	}
	affected = 0
	*calls = nil
	if err := st.markSynced(7, 3); err != nil || len(dbCalls(*calls)) != 2 {
		t.Fatalf("edited row: %d calls, %v", len(dbCalls(*calls)), err)
	}
	for _, c := range dbCalls(*calls) {
		assertGuard(t, c.args["sql"].(string))
	}
}

func TestStoreSyncClaim(t *testing.T) {
	cell := `[{"id":4,"op":"create","entity_id":null,"slug":"a-v-b-2026-12-13","version":2,"tried":true,` +
		`"kickoff":"2026-12-13T14:00:00+00:00","round":null,"home_name":"A","away_name":"B","home_team":"a-team",` +
		`"away_team":null,"competition":"League","division":null,"venue":null,"venue_text":"Ground","state":"scheduled","state_reason":null}]`
	calls := fakeHost(queryCells(cell))
	rows, err := sqlStore{}.claim(15)
	if err != nil || len(rows) != 1 {
		t.Fatalf("claim = %v, %v", rows, err)
	}
	r := rows[0]
	if r.ID != 4 || r.Op != "create" || r.EntityID != "" || r.Version != 2 || !r.Tried || r.Slug != "a-v-b-2026-12-13" {
		t.Fatalf("row = %+v", r)
	}
	if !r.View.Kickoff.Equal(time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)) || r.View.HomeName != "A" ||
		r.View.HomeTeam != "a-team" || r.View.Competition != "League" || r.View.VenueText != "Ground" || r.View.Round != 0 {
		t.Fatalf("view = %+v", r.View)
	}
	sql := (*calls)[0].args["sql"].(string)
	assertGuard(t, sql)
	if !strings.Contains(sql, "r.id = u.result_id") || !strings.Contains(sql, "'home_score', r.home_score") {
		t.Fatal("claim must carry the result score")
	}
	if !strings.Contains(sql, "FOR UPDATE SKIP LOCKED") {
		t.Fatal("claim must lease with SKIP LOCKED")
	}
	if a := (*calls)[0].args["args"].([]any); len(a) != 1 || a[0] != float64(15) {
		t.Fatalf("claim args %v", a)
	}
}
