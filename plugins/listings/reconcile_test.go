package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const dbClock = `{"t":"2027-01-01T12:00:00Z"}`

// maintain runs one cron tick through the guest dispatcher.
func maintain(t *testing.T) {
	t.Helper()
	if _, err := guest.Handle(guest.CronExport("maintain"), []byte(`{}`)); err != nil {
		t.Fatalf("maintain returned an error: %v", err)
	}
}

// sweepDone seeds the enquiry cleanup state as run an hour ago, so a tick does
// not run it.
func sweepDone(h *fakeHost) {
	h.kv[keySweep] = json.RawMessage(`{"pass":1,"last_complete_at":"2027-01-01T11:00:00Z"}`)
}

// listHost is a fake host whose entities.list serves pages from catalog: slug ->
// pages, page i is answered for the cursor "c<i>" ("" for page 0), and every page
// but the last carries the next cursor.
func listHost(t *testing.T, catalog map[string][][]string) *fakeHost {
	h := newFakeHost(t)
	sweepDone(h)
	h.answer = func(c call) (string, error) { return dbClock, nil }
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn != sdk.FnEntitiesList {
			t.Errorf("reconcile called %s", fn)
		}
		slug, _ := a["schema_slug"].(string)
		pages, ok := catalog[slug]
		if !ok {
			return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such type"}
		}
		if (a["limit"] != listPageSize && a["limit"] != 50 && a["limit"] != smallestPage) || a["status"] != "published" {
			t.Errorf("list args = %v", a)
		}
		cur, _ := a["cursor"].(string)
		i := 0
		if cur != "" {
			if _, err := fmt.Sscanf(cur, "c%d", &i); err != nil || i >= len(pages) {
				return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "bad cursor"}
			}
		}
		items := make([]map[string]any, 0, len(pages[i]))
		for _, id := range pages[i] {
			items = append(items, map[string]any{"id": id, "schema_slug": slug, "name": "Entry " + id, "status": "published",
				"attributes": map[string]any{"price": 100.0}})
		}
		next := any(nil)
		if i+1 < len(pages) {
			next = fmt.Sprintf("c%d", i+1)
		}
		b, _ := json.Marshal(map[string]any{"items": items, "next_cursor": next})
		return string(b), nil
	}
	return h
}

func ids(prefix string, from, to int) []string {
	var out []string
	for i := from; i < to; i++ {
		out = append(out, fmt.Sprintf("%s%d", prefix, i))
	}
	return out
}

func state(t *testing.T, h *fakeHost) passState {
	t.Helper()
	var st passState
	raw, ok := h.kv[keyCursor]
	if !ok {
		t.Fatal("backfill_cursor not set")
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func upserts(h *fakeHost) (n, rows int) {
	for _, c := range h.calls {
		if c.sql == upsertSQL {
			var r []entryRow
			_ = json.Unmarshal([]byte(c.args[0].(string)), &r)
			n++
			rows += len(r)
		}
	}
	return
}

func sweeps(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "DELETE FROM lst_entries") {
			out = append(out, c)
		}
	}
	return out
}

func TestImportOnlyMarks(t *testing.T) {
	h := listHost(t, nil)
	in, _ := json.Marshal(sdk.ImportEvent{})
	if _, err := guest.Handle(sdk.ImportCompleted.Export(), in); err != nil {
		t.Fatal(err)
	}
	if len(h.entityCalls) != 0 || len(h.calls) != 0 {
		t.Fatalf("entities %d db %d", len(h.entityCalls), len(h.calls))
	}
	var sets int
	for _, c := range h.kvCalls {
		if c.fn != sdk.FnKVSet {
			t.Errorf("kv call %s", c.fn)
		}
		sets++
	}
	if sets != 1 {
		t.Fatalf("kv.set calls = %d", sets)
	}
	var rq request
	if err := json.Unmarshal(h.kv[keyRequested], &rq); err != nil || rq.At != "2027-01-01T12:00:00Z" {
		t.Fatalf("mark = %s", h.kv[keyRequested])
	}
	if _, ok := h.kv[keyCursor]; ok {
		t.Error("import wrote backfill_cursor")
	}
}

func TestMaintainPassIndexesThreePages(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 200), ids("b", 0, 200), ids("c", 0, 50)}})
	in, _ := json.Marshal(sdk.ImportEvent{})
	if _, err := guest.Handle(sdk.ImportCompleted.Export(), in); err != nil {
		t.Fatal(err)
	}
	maintain(t)
	if len(h.entityCalls) != 3 {
		t.Fatalf("entities.list calls = %d", len(h.entityCalls))
	}
	if n, rows := upserts(h); n != 3 || rows != 450 {
		t.Fatalf("upserts %d rows %d", n, rows)
	}
	sw := sweeps(h)
	if len(sw) != 1 || sw[0].args[0] != "2027-01-01T12:00:00Z" {
		t.Fatalf("sweeps = %+v", sw)
	}
	st := state(t, h)
	if st.Active || st.Cursor != "" || st.LastCompleteAt == "" {
		t.Fatalf("state = %+v", st)
	}
	// The sweep comes after the last upsert.
	lastUpsert, sweepAt := -1, -1
	for i, c := range h.calls {
		if c.sql == upsertSQL {
			lastUpsert = i
		} else if strings.HasPrefix(c.sql, "DELETE") {
			sweepAt = i
		}
	}
	if sweepAt < lastUpsert {
		t.Error("sweep before the last upsert")
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

func TestMaintainFollowsShortPageWithCursor(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 3), {}, ids("b", 0, 1)}})
	maintain(t)
	if len(h.entityCalls) != 3 {
		t.Fatalf("entities.list calls = %d, want 3", len(h.entityCalls))
	}
	if n, rows := upserts(h); n != 2 || rows != 4 {
		t.Fatalf("upserts %d rows %d", n, rows)
	}
	if len(sweeps(h)) != 1 {
		t.Error("no sweep")
	}
}

func TestMaintainBudgetCutOffResumes(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 200), ids("b", 0, 200), ids("c", 0, 50)}})
	clock := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) } })
	orig := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		out, err := orig(fn, a)
		clock = clock.Add(passBudget) // the first page uses the whole budget
		return out, err
	}
	maintain(t)
	if len(h.entityCalls) != 1 || len(sweeps(h)) != 0 {
		t.Fatalf("calls %d sweeps %d", len(h.entityCalls), len(sweeps(h)))
	}
	st := state(t, h)
	if !st.Active || st.Cursor != "c1" {
		t.Fatalf("state = %+v", st)
	}
	h.entities = func(fn string, a map[string]any) (string, error) {
		clock = clock.Add(time.Second)
		return orig(fn, a)
	}
	h.entityCalls = nil
	maintain(t)
	if len(h.entityCalls) != 2 {
		t.Fatalf("resume made %d list calls, want 2", len(h.entityCalls))
	}
	if len(sweeps(h)) != 1 || state(t, h).Active {
		t.Fatalf("pass not completed: %+v", state(t, h))
	}
}

func TestMaintainListErrorDeletesNothing(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 5)}})
	h.entities = func(string, map[string]any) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	maintain(t)
	if len(sweeps(h)) != 0 {
		t.Fatal("sweep after an error")
	}
	if st := state(t, h); !st.Active {
		t.Fatalf("state = %+v", st)
	}
}

func TestMaintainSettingsErrorSkipsTheRun(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 5)}})
	saved := `{"started_at":"2027-01-01T11:00:00Z","slugs":["listing"],"cursor":"","active":true}`
	h.kv[keyCursor] = json.RawMessage(saved)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return orig(fn, args, out)
	}
	maintain(t)
	if len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Fatalf("db calls %d, list calls %d", len(h.calls), len(h.entityCalls))
	}
	if string(h.kv[keyCursor]) != saved {
		t.Fatalf("pass state changed: %s", h.kv[keyCursor])
	}
}

func TestMaintainInvalidCursorRestartsNextTick(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 5)}})
	h.kv[keyCursor] = json.RawMessage(`{"started_at":"2027-01-01T11:00:00Z","slugs":["listing"],"cursor":"c9","active":true}`)
	maintain(t)
	if len(sweeps(h)) != 0 || state(t, h).Active {
		t.Fatalf("state = %+v sweeps %d", state(t, h), len(sweeps(h)))
	}
	maintain(t) // a new pass from the start
	if len(sweeps(h)) != 1 {
		t.Fatal("new pass did not complete")
	}
}

func TestMaintainNotFoundTypeIsEmpty(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 2)}})
	h.settings = `{"schema_slugs":"listing,offer"}`
	maintain(t)
	if len(sweeps(h)) != 1 || state(t, h).Active {
		t.Fatalf("pass not completed: %+v", state(t, h))
	}
	if n, rows := upserts(h); n != 1 || rows != 2 {
		t.Fatalf("upserts %d rows %d", n, rows)
	}
}

func TestMaintainCompletedStateStartsNewPass(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 2)}})
	h.kv[keyCursor] = json.RawMessage(`{"started_at":"2027-01-01T10:00:00Z","slugs":["listing"],"slug_idx":1,"active":false,"last_complete_at":"2027-01-01T10:00:01Z"}`)
	maintain(t)
	if len(h.entityCalls) != 1 || len(sweeps(h)) != 1 {
		t.Fatalf("list %d sweeps %d", len(h.entityCalls), len(sweeps(h)))
	}
	if st := state(t, h); st.StartedAt != "2027-01-01T12:00:00Z" || st.LastCompleteAt != "2027-01-01T12:00:00Z" {
		t.Fatalf("state = %+v", st)
	}
}

func TestMaintainImportRestartsActivePass(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 2)}})
	h.kv[keyCursor] = json.RawMessage(`{"started_at":"2027-01-01T11:00:00Z","slugs":["listing"],"slug_idx":0,"cursor":"c1","active":true}`)
	h.kv[keyRequested] = json.RawMessage(`{"at":"2027-01-01T11:30:00Z"}`)
	maintain(t)
	if len(h.entityCalls) != 1 {
		t.Fatalf("list calls = %d", len(h.entityCalls))
	}
	if len(sweeps(h)) != 1 || sweeps(h)[0].args[0] != "2027-01-01T12:00:00Z" {
		t.Fatalf("sweeps = %+v", sweeps(h))
	}
}

func TestMaintainActivePassContinuesWithoutImport(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 2), ids("b", 0, 2)}})
	h.kv[keyCursor] = json.RawMessage(`{"started_at":"2027-01-01T11:00:00Z","slugs":["listing"],"slug_idx":0,"cursor":"c1","active":true}`)
	h.kv[keyRequested] = json.RawMessage(`{"at":"2027-01-01T10:30:00Z"}`)
	maintain(t)
	if n, rows := upserts(h); n != 1 || rows != 2 {
		t.Fatalf("upserts %d rows %d", n, rows)
	}
	if sw := sweeps(h); len(sw) != 1 || sw[0].args[0] != "2027-01-01T11:00:00Z" {
		t.Fatalf("sweeps = %+v", sw)
	}
}

func TestMaintainFirstTickIsFullBackfill(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 4)}})
	maintain(t)
	if n, rows := upserts(h); n != 1 || rows != 4 {
		t.Fatalf("upserts %d rows %d", n, rows)
	}
	if st := state(t, h); st.Active || st.LastCompleteAt == "" {
		t.Fatalf("state = %+v", st)
	}
}

func TestMaintainNeverReadsSiteOrWritesEntities(t *testing.T) {
	// The fake host fails the test on any function it does not know, so a
	// site.info read or an entity write would show up here.
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 2)}})
	maintain(t)
	for _, c := range h.entityCalls {
		if c.fn != sdk.FnEntitiesList {
			t.Errorf("entity call %s", c.fn)
		}
	}
}

func TestMaintainSkipsUnpublishedItems(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {{"a", "b"}}})
	orig := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		out, err := orig(fn, a)
		return strings.Replace(out, `"name":"Entry b","schema_slug":"listing","status":"published"`, `"name":"Entry b","schema_slug":"listing","status":"draft"`, 1), err
	}
	maintain(t)
	if _, rows := upserts(h); rows != 1 {
		t.Fatalf("rows = %d, want 1", rows)
	}
}

func TestMaintainWritesALargePageInBoundedChunks(t *testing.T) {
	h := newFakeHost(t)
	sweepDone(h)
	h.answer = func(c call) (string, error) { return dbClock, nil }
	h.entities = func(fn string, a map[string]any) (string, error) {
		items := make([]map[string]any, 0, listPageSize)
		for i := 0; i < listPageSize; i++ {
			attrs := map[string]any{"price": 100.0, "content": strings.Repeat("x", 20000)}
			for k := 0; k < 40; k++ { // many small values: about 4 KiB of facets per entry
				attrs[fmt.Sprintf("feature_%02d", k)] = strings.Repeat("\\\"y", 40)
			}
			items = append(items, map[string]any{"id": fmt.Sprintf("e%d", i), "schema_slug": "listing", "name": "Entry", "status": "published", "attributes": attrs})
		}
		b, _ := json.Marshal(map[string]any{"items": items, "next_cursor": nil})
		return string(b), nil
	}
	maintain(t)
	writes, rows := 0, 0
	for _, c := range h.calls {
		if !strings.HasPrefix(c.sql, "INSERT INTO lst_entries") {
			continue
		}
		writes++
		body, _ := json.Marshal(map[string]any{"sql": c.sql, "args": c.args})
		if len(body) > 512<<10 {
			t.Errorf("db.exec request is %d bytes", len(body))
		}
		var got []map[string]any
		if err := json.Unmarshal([]byte(c.args[0].(string)), &got); err != nil {
			t.Fatal(err)
		}
		rows += len(got)
		if _, has := got[0]["facets"].(map[string]any)["content"]; has {
			t.Error("the body is stored in facets")
		}
	}
	if writes < 2 || rows != listPageSize {
		t.Fatalf("writes %d rows %d", writes, rows)
	}
	if len(sweeps(h)) != 1 {
		t.Fatal("pass did not complete")
	}
}

func TestMaintainOversizedListShrinksTheLimit(t *testing.T) {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 3), ids("b", 0, 3)}})
	inner := h.entities
	var limits []any
	h.entities = func(fn string, a map[string]any) (string, error) {
		limits = append(limits, a["limit"])
		if a["limit"] != 10 {
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "result too large"}
		}
		a["limit"] = listPageSize // the inner fake only serves the default size
		return inner(fn, a)
	}
	maintain(t)
	want := []any{200, 50, 10, 10}
	if fmt.Sprint(limits) != fmt.Sprint(want) {
		t.Fatalf("limits = %v, want %v", limits, want)
	}
	if len(sweeps(h)) != 1 || !strings.Contains(strings.Join(func() (o []string) {
		for _, c := range h.calls {
			o = append(o, c.sql)
		}
		return
	}(), "|"), "INSERT INTO lst_entries") {
		t.Fatal("the pass did not index and complete")
	}
}

// dueSweepHost is a list host whose cleanup is due and whose enquiries table is empty.
func dueSweepHost(t *testing.T) *fakeHost {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 3)}})
	delete(h.kv, keySweep)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "DISTINCT form_slug") {
			return `[]`, nil
		}
		return dbClock, nil
	}
	return h
}

func TestMaintainRunsTheDueSweepThenTheReconcile(t *testing.T) {
	h := dueSweepHost(t)
	maintain(t)
	var st sweepState
	if err := json.Unmarshal(h.kv[keySweep], &st); err != nil || st.Pass != 1 || st.LastCompleteAt == "" {
		t.Fatalf("sweep state = %s", h.kv[keySweep])
	}
	if n, rows := upserts(h); n != 1 || rows != 3 {
		t.Fatalf("upserts %d rows %d", n, rows)
	}
	formsAt, upsertAt := -1, -1
	for i, c := range h.calls {
		if strings.Contains(c.sql, "DISTINCT form_slug") {
			formsAt = i
		}
		if c.sql == upsertSQL {
			upsertAt = i
		}
	}
	if formsAt < 0 || formsAt > upsertAt {
		t.Fatalf("forms query at %d, upsert at %d", formsAt, upsertAt)
	}
}

func TestMaintainSweepRunsWhenSettingsAreUnreadable(t *testing.T) {
	h := dueSweepHost(t)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return orig(fn, args, out)
	}
	maintain(t)
	if _, ok := h.kv[keySweep]; !ok {
		t.Fatal("the sweep did not run")
	}
	if len(h.entityCalls) != 0 {
		t.Fatalf("list calls = %d", len(h.entityCalls))
	}
}

func TestImportCompletedNeverRunsTheSweep(t *testing.T) {
	h := dueSweepHost(t)
	in, _ := json.Marshal(sdk.ImportEvent{})
	if _, err := guest.Handle(sdk.ImportCompleted.Export(), in); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 0 {
		t.Fatalf("db calls = %d", len(h.calls))
	}
	if _, ok := h.kv[keySweep]; ok {
		t.Fatal("sweep state written")
	}
}

// TestMaintainSlowRefsShrinkPage: a page whose references cannot be resolved
// within the budget is not written, but the next tick asks for a smaller page,
// so the cursor moves instead of repeating the same cut forever.
func TestMaintainSlowRefsShrinkPage(t *testing.T) {
	h := newFakeHost(t)
	sweepDone(h)
	h.answer = func(c call) (string, error) { return dbClock, nil }
	clock := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) } })
	var limits []int
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			clock = clock.Add(100 * time.Millisecond) // every reference read is slow
			return `{"id":"x","name":"Cat","status":"published"}`, nil
		}
		limit, _ := a["limit"].(int)
		limits = append(limits, limit)
		cur, _ := a["cursor"].(string) // each page has its own references, so none is memoised
		items := make([]map[string]any, 0, limit)
		for i := 0; i < limit; i++ {
			id := fmt.Sprintf("e%s_%d", cur, i)
			items = append(items, map[string]any{"id": id, "schema_slug": "listing", "name": id, "status": "published",
				"attributes": map[string]any{"categories": []any{"cat" + id}}})
		}
		b, _ := json.Marshal(map[string]any{"items": items, "next_cursor": "c1"})
		return string(b), nil
	}
	for tick := 0; tick < 4 && state2(h).Cursor == ""; tick++ {
		maintain(t)
	}
	if st := state(t, h); st.Cursor != "c1" {
		t.Fatalf("cursor never moved; list sizes asked: %v, state %+v", limits, st)
	}
	if len(limits) < 2 || limits[0] != listPageSize || limits[1] >= limits[0] {
		t.Errorf("page size did not shrink after a cut: %v", limits)
	}
}

// state2 is the saved pass state, or the zero value before the first tick.
func state2(h *fakeHost) passState {
	var st passState
	if raw, ok := h.kv[keyCursor]; ok {
		_ = json.Unmarshal(raw, &st)
	}
	return st
}

// catchup runs one catchup tick through the guest dispatcher.
func catchup(t *testing.T) {
	t.Helper()
	if _, err := guest.Handle(guest.CronExport("catchup"), []byte(`{}`)); err != nil {
		t.Fatalf("catchup returned an error: %v", err)
	}
}

// catchupHost wraps listHost: a limit-10 list is the drift probe and answers the
// ten newest entries n1..n10 (version 3); the count query answers how many of
// the probed entries the index holds: all (held) or none. probes counts the
// drift calls.
func catchupHost(t *testing.T, held bool, probes *int) *fakeHost {
	h := listHost(t, map[string][][]string{"listing": {ids("a", 0, 3)}})
	list := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["limit"] == probeSize {
			*probes++
			var items []string
			for i := 1; i <= probeSize; i++ {
				items = append(items, fmt.Sprintf(`{"id":"n%d","version":3,"status":"published"}`, i))
			}
			return `{"items":[` + strings.Join(items, ",") + `],"next_cursor":null}`, nil
		}
		return list(fn, a)
	}
	answer := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "count(*)") {
			if held {
				var ids []json.RawMessage
				_ = json.Unmarshal([]byte(c.args[0].(string)), &ids)
				return fmt.Sprintf(`{"n":%d}`, len(ids)), nil
			}
			return `{"n":0}`, nil
		}
		return answer(c)
	}
	return h
}

const completedFiveMinAgo = `{"started_at":"2027-01-01T11:54:00Z","slugs":["listing"],"slug_idx":0,"cursor":"","active":false,"last_complete_at":"2027-01-01T11:55:00Z","rows_ver":2}`

func TestCatchupDueRules(t *testing.T) {
	var probes int
	h := catchupHost(t, true, &probes)
	s := defaultSettings()
	s.SchemaSlugs = []string{"listing"}
	st := passState{Slugs: []string{"listing"}, LastCompleteAt: "2027-01-01T11:55:00Z", RowsVer: rowsVersion}
	if catchupDue(st, request{}, s) {
		t.Error("an up to date index is due")
	}
	old := st
	old.RowsVer = 0
	if !catchupDue(old, request{}, s) {
		t.Error("an old rows stamp is not due")
	}
	moved := st
	moved.Slugs = []string{"offer"}
	if !catchupDue(moved, request{}, s) {
		t.Error("changed schema_slugs are not due")
	}
	answer := h.answer
	h.answer = func(c call) (string, error) { // item 4 of the 10 is missing
		if strings.Contains(c.sql, "count(*)") {
			return `{"n":9}`, nil
		}
		return answer(c)
	}
	if !catchupDue(st, request{}, s) {
		t.Error("one of the ten newest missing is not due")
	}
}

func TestCatchupPassWritesRowsStamp(t *testing.T) {
	var probes int
	h := catchupHost(t, true, &probes)
	h.kv[keyCursor] = json.RawMessage(strings.Replace(completedFiveMinAgo, `,"rows_ver":2`, "", 1))
	catchup(t)
	if st := state(t, h); st.RowsVer != rowsVersion || st.Active {
		t.Fatalf("state = %+v", st)
	}
	if n, _ := upserts(h); n != 1 {
		t.Errorf("upserts %d, want one full pass", n)
	}
}

func TestCatchupFirstTickFillsTheIndex(t *testing.T) {
	var probes int
	h := catchupHost(t, true, &probes)
	catchup(t)
	if n, rows := upserts(h); n != 1 || rows != 3 {
		t.Fatalf("upserts %d rows %d", n, rows)
	}
	if st := state(t, h); st.Active || st.LastCompleteAt == "" || st.UpdatedAt == "" {
		t.Fatalf("state = %+v", st)
	}
	if probes != 0 {
		t.Errorf("drift probes = %d", probes)
	}
}

func TestCatchupQuietWhenIndexHoldsNewest(t *testing.T) {
	var probes int
	h := catchupHost(t, true, &probes)
	h.kv[keyCursor] = json.RawMessage(completedFiveMinAgo)
	catchup(t)
	if n, _ := upserts(h); n != 0 || len(sweeps(h)) != 0 || len(h.logs) != 0 || probes != 1 {
		t.Fatalf("upserts %d sweeps %d logs %v probes %d", n, len(sweeps(h)), h.logs, probes)
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

func TestCatchupIndexesAMissingNewestEntry(t *testing.T) {
	var probes int
	h := catchupHost(t, false, &probes)
	h.kv[keyCursor] = json.RawMessage(completedFiveMinAgo)
	catchup(t)
	if n, rows := upserts(h); n != 1 || rows != 3 {
		t.Fatalf("upserts %d rows %d", n, rows)
	}
	if st := state(t, h); st.Active || st.LastCompleteAt != "2027-01-01T12:00:00Z" {
		t.Fatalf("state = %+v", st)
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

func TestCatchupImportAfterLastPass(t *testing.T) {
	var probes int
	h := catchupHost(t, true, &probes)
	h.kv[keyCursor] = json.RawMessage(completedFiveMinAgo)
	h.kv[keyRequested] = json.RawMessage(`{"at":"2027-01-01T11:58:00Z"}`)
	catchup(t)
	if n, _ := upserts(h); n != 1 || probes != 0 {
		t.Fatalf("upserts %d probes %d", n, probes)
	}
}

func TestCatchupLeavesAFreshActivePassAlone(t *testing.T) {
	active := func(updated string) string {
		return `{"started_at":"2027-01-01T11:59:00Z","slugs":["listing"],"slug_idx":0,"cursor":"","active":true` + updated + `}`
	}
	var probes int
	h := catchupHost(t, true, &probes)
	h.kv[keyCursor] = json.RawMessage(active(`,"updated_at":"2027-01-01T11:59:55Z"`))
	catchup(t)
	if len(h.entityCalls) != 0 || len(h.calls) != 0 {
		t.Fatalf("fresh pass touched: list %d db %d", len(h.entityCalls), len(h.calls))
	}
	for _, updated := range []string{`,"updated_at":"2027-01-01T11:58:00Z"`, ``} {
		h := catchupHost(t, true, &probes)
		h.kv[keyCursor] = json.RawMessage(active(updated))
		catchup(t)
		if n, _ := upserts(h); n != 1 {
			t.Errorf("stale pass (%q) not resumed: upserts %d", updated, n)
		}
	}
}

func TestCatchupNeverRunsTheSweep(t *testing.T) {
	h := dueSweepHost(t)
	catchup(t)
	if _, ok := h.kv[keySweep]; ok {
		t.Fatal("enquiry sweep state written")
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "DISTINCT form_slug") {
			t.Fatalf("enquiry sweep ran: %s", c.sql)
		}
	}
}

func TestCatchupSettingsUnreadableIsSilent(t *testing.T) {
	var probes int
	h := catchupHost(t, false, &probes)
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	catchup(t)
	if len(h.logs) != 0 || len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Fatalf("logs %v db %d list %d", h.logs, len(h.calls), len(h.entityCalls))
	}
}

func TestCatchupBacksOffAfterAFailedPass(t *testing.T) {
	var probes int
	h := catchupHost(t, true, &probes)
	answer := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == upsertSQL {
			return "", errors.New("rejected")
		}
		return answer(c)
	}
	clock := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) } })

	catchup(t)
	first := len(h.entityCalls)
	if first == 0 {
		t.Fatal("the first tick did not try")
	}
	clock = clock.Add(time.Minute)
	catchup(t)
	if len(h.entityCalls) != first {
		t.Fatalf("a tick one minute after a failure did work: %d list calls, want %d", len(h.entityCalls), first)
	}
	clock = clock.Add(catchupBackoff)
	catchup(t)
	if len(h.entityCalls) == first {
		t.Fatal("catchup never retried after the back-off")
	}
}
