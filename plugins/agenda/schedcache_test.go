package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// isVersionQuery says whether the host call args carry the schedule version query.
func isVersionQuery(args any) bool {
	m, ok := args.(map[string]any)
	return ok && m["sql"] == scheduleVersionSQL
}

// cacheHost fakes the version and the schedule query and counts both.
type cacheHost struct {
	version  string // JSON object answered to the version query
	settings string // JSON answered to settings.get; empty means two rooms
	verErr   error
	dataErr  error
	rows     []publicRow
	versions int
	schedule int
}

func (h *cacheHost) install(t *testing.T) {
	t.Helper()
	resetScheduleCache()
	t.Cleanup(resetScheduleCache)
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			if h.settings != "" {
				return json.Unmarshal([]byte(h.settings), out)
			}
			return json.Unmarshal([]byte(`{"rooms":["Main","Studio"]}`), out)
		case "db.query":
			if isVersionQuery(args) {
				h.versions++
				if h.verErr != nil {
					return h.verErr
				}
				return json.Unmarshal([]byte(`{"rows":[[`+h.version+`]]}`), out)
			}
			h.schedule++
			if h.dataErr != nil {
				return h.dataErr
			}
			b, _ := json.Marshal(h.rows)
			return json.Unmarshal([]byte(`{"rows":[[`+string(b)+`]]}`), out)
		}
		return errors.New("unexpected " + fn)
	}
}

func newCacheHost(t *testing.T) *cacheHost {
	h := &cacheHost{
		version: `{"sc":2,"sm":"2026-05-01 10:00:00+00","pc":1,"pm":"2026-05-01 09:00:00+00"}`,
		rows: []publicRow{
			{EntryID: "a", Slug: "a", Title: "Opening", Day: "2026-06-03", StartMin: 600, EndMin: 660, Room: "Main", Kind: "session", Track: "Web"},
			{EntryID: "b", Slug: "b", Title: "Later", Day: "2026-06-04", StartMin: 600, EndMin: 660, Room: "Main", Kind: "session", Track: "Data"},
		},
	}
	h.install(t)
	return h
}

func TestScheduleCacheHit(t *testing.T) {
	h := newCacheHost(t)
	for i := 0; i < 3; i++ {
		rows, _, err := loadSchedule()
		if err != nil || len(rows) != 2 {
			t.Fatalf("load %d: rows=%d err=%v", i, len(rows), err)
		}
	}
	if h.schedule != 1 || h.versions != 3 {
		t.Errorf("schedule queries = %d, version queries = %d; want 1 and 3", h.schedule, h.versions)
	}
}

func TestScheduleCacheReloadsOnVersionChange(t *testing.T) {
	for _, change := range []string{
		`{"sc":3,"sm":"2026-05-01 10:00:00+00","pc":1,"pm":"2026-05-01 09:00:00+00"}`,
		`{"sc":2,"sm":"2026-05-02 10:00:00+00","pc":1,"pm":"2026-05-01 09:00:00+00"}`,
		`{"sc":2,"sm":"2026-05-01 10:00:00+00","pc":2,"pm":"2026-05-01 09:00:00+00"}`,
		`{"sc":2,"sm":"2026-05-01 10:00:00+00","pc":1,"pm":"2026-05-03 09:00:00+00"}`,
	} {
		h := newCacheHost(t)
		loadSchedule()
		h.version = change
		loadSchedule()
		loadSchedule()
		if h.schedule != 2 {
			t.Errorf("version %s: schedule queries = %d, want 2", change, h.schedule)
		}
	}
}

func TestScheduleCacheVersionErrorFallsBack(t *testing.T) {
	h := newCacheHost(t)
	h.verErr = errors.New("boom")
	for i := 0; i < 2; i++ {
		if rows, _, err := loadSchedule(); err != nil || len(rows) != 2 {
			t.Fatalf("rows=%d err=%v", len(rows), err)
		}
	}
	if h.schedule != 2 || schedCache.version != "" {
		t.Errorf("schedule queries = %d, cached %q; want 2 and nothing", h.schedule, schedCache.version)
	}
}

func TestScheduleCacheDataErrorLeavesCacheClean(t *testing.T) {
	h := newCacheHost(t)
	h.dataErr = errors.New("secret host text")
	if _, _, err := loadSchedule(); err == nil {
		t.Fatal("want the data error")
	}
	if schedCache.version != "" || schedCache.rows != nil {
		t.Errorf("cache = %+v", schedCache)
	}
	h.dataErr = nil
	if rows, _, err := loadSchedule(); err != nil || len(rows) != 2 {
		t.Errorf("recovery: rows=%d err=%v", len(rows), err)
	}
}

// A cached render must equal an uncached one for any day and track: the shared
// rows are never sorted or changed in place.
func TestScheduleCacheRowsStayReadOnly(t *testing.T) {
	h := newCacheHost(t)
	h.rows = append(h.rows, publicRow{EntryID: "c", Slug: "c", Title: "Early", Day: "2026-06-03", StartMin: 540, EndMin: 570, Room: "Studio", Kind: "session", Track: "Web", Locale: "fr"})
	queries := []map[string]string{{"day": "2026-06-04"}, {"track": "Web"}, nil, {"day": "2026-06-03", "track": "Data"}}
	render := func(path string, q map[string]string) []sdk.Block {
		out, err := pageFilter(gridPage(path, q))
		if err != nil {
			t.Fatal(err)
		}
		return out.Blocks
	}
	var want [][]sdk.Block
	for _, q := range queries {
		resetScheduleCache()
		want = append(want, render("/agenda", q), render("/my-agenda", q))
	}
	resetScheduleCache()
	for round := 0; round < 2; round++ {
		for i, q := range queries {
			if got := render("/agenda", q); !reflect.DeepEqual(got, want[2*i]) {
				t.Errorf("round %d /agenda %v differs from an uncached render", round, q)
			}
			if got := render("/my-agenda", q); !reflect.DeepEqual(got, want[2*i+1]) {
				t.Errorf("round %d /my-agenda %v differs from an uncached render", round, q)
			}
		}
	}
	if !strings.HasPrefix(h.rows[0].EntryID, "a") || h.schedule < 2 {
		t.Errorf("unexpected host state: %d schedule queries", h.schedule)
	}
}

// A write that commits late carries an older now() than the newest row, so the
// newest updated_at and both counts stay as they were. The version must be
// built from something that still moves (the sum of the epochs), never max().
func TestScheduleVersionNotAMax(t *testing.T) {
	if strings.Contains(scheduleVersionSQL, "max(") || !strings.Contains(scheduleVersionSQL, "sum(") {
		t.Errorf("the version must move on any row change, not only on a new maximum:\n%s", scheduleVersionSQL)
	}
	h := newCacheHost(t)
	loadSchedule()
	h.version = `{"sc":2,"sm":"3600000000.000001","pc":1,"pm":"1800000000.000000"}`
	loadSchedule()
	// The same counts, a different sum: the late commit moved the version.
	h.version = `{"sc":2,"sm":"3600000000.000002","pc":1,"pm":"1800000000.000000"}`
	loadSchedule()
	if h.schedule != 3 {
		t.Errorf("schedule queries = %d, want 3", h.schedule)
	}
}
