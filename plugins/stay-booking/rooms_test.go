package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func TestListRoomsPagesByCursor(t *testing.T) {
	h := newFakeHost(t)
	var cursors []any
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] != roomSchema || a["limit"] != listLimit {
			t.Errorf("args = %v", a)
		}
		cursors = append(cursors, a["cursor"])
		switch a["cursor"] {
		case nil:
			return `{"items":[{"id":"a"},{"id":"b"}],"next_cursor":"c1"}`, nil
		case "c1": // short page that still has a cursor
			return `{"items":[{"id":"c"}],"next_cursor":"c2"}`, nil
		}
		return `{"items":[{"id":"d"}],"next_cursor":null}`, nil
	}
	got, err := listRooms()
	if err != nil || len(got) != 4 || got[3].ID != "d" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if len(cursors) != 3 {
		t.Errorf("cursors = %v", cursors)
	}
}

func TestListRoomsCapsPages(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[],"next_cursor":"more"}`, nil
	}
	if _, err := listRooms(); err == nil {
		t.Error("endless cursors must end in an error")
	}
	if len(h.entityCalls) != maxListPages {
		t.Errorf("%d pages, want %d", len(h.entityCalls), maxListPages)
	}
}

func TestRoomRow(t *testing.T) {
	cases := []struct {
		name             string
		e                roomEntry
		adults, children int
		size             any
		active           bool
	}{
		{"published", roomEntry{Status: "published", Attributes: map[string]any{"max_adults": 3.0, "max_children": 1.0, "size_m2": 24.0}}, 3, 1, 24, true},
		{"draft, missing attributes", roomEntry{Status: "draft"}, 2, 0, nil, false},
		{"size 0 is NULL", roomEntry{Status: "published", Attributes: map[string]any{"size_m2": 0.0}}, 2, 0, nil, true},
		{"strings", roomEntry{Status: "published", Attributes: map[string]any{"max_adults": "4", "max_children": "2", "size_m2": "30"}}, 4, 2, 30, true},
		{"clamped", roomEntry{Status: "published", Attributes: map[string]any{"max_adults": 99.0, "max_children": -3.0, "size_m2": 99999.0}}, 20, 0, 10000, true},
		{"adults below 1", roomEntry{Status: "published", Attributes: map[string]any{"max_adults": 0.0}}, 1, 0, nil, true},
		{"junk", roomEntry{Status: "published", Attributes: map[string]any{"max_adults": "x", "size_m2": true}}, 2, 0, nil, true},
	}
	for _, c := range cases {
		r := roomRow(c.e)
		if r["max_adults"] != c.adults || r["max_children"] != c.children || r["size_m2"] != c.size || r["active"] != c.active {
			t.Errorf("%s: %v", c.name, r)
		}
	}
}

func TestRoomRowStayKind(t *testing.T) {
	for name, attrs := range map[string]map[string]any{
		"missing": nil, "room": {"stay_kind": "room"}, "empty": {"stay_kind": ""},
		"other case": {"stay_kind": "Entire_Place"}, "not a string": {"stay_kind": 42},
	} {
		if got := roomRow(roomEntry{Status: "published", Attributes: attrs})["stay_kind"]; got != "room" {
			t.Errorf("%s: stay_kind = %v, want room", name, got)
		}
	}
	if got := roomRow(roomEntry{Attributes: map[string]any{"stay_kind": "entire_place"}})["stay_kind"]; got != "entire_place" {
		t.Errorf("stay_kind = %v, want entire_place", got)
	}
}

func TestUpsertRoomsMarksMissingInactive(t *testing.T) {
	h := newFakeHost(t)
	if err := upsertRooms([]map[string]any{{"id": "a"}}, true); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 1 || len(c[0].args) != 2 || c[0].args[1] != true {
		t.Fatalf("calls = %+v", c)
	}
	for _, want := range []string{"active = false", "NOT IN (SELECT id FROM r)", "ON CONFLICT (id) DO UPDATE", "stay_kind = EXCLUDED.stay_kind"} {
		if !strings.Contains(c[0].sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	if strings.Contains(strings.ToUpper(c[0].sql), "DELETE") {
		t.Error("room types are never deleted")
	}
	assertGuardWords(t, c[0].sql)
}

func TestSyncRoomsWritesOnce(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"id":"a","slug":"s","name":"N","status":"published"},{"id":"b","status":"draft"},{"status":"published"}],"next_cursor":null}`, nil
	}
	if err := syncRooms(); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].args[1] != true {
		t.Fatalf("calls = %+v", c)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(c[0].args[0].(string)), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	if rows[0]["active"] != true || rows[1]["active"] != false {
		t.Errorf("rows = %v", rows)
	}
}

// fire runs an entity hook the way the host does.
func fire(t *testing.T, hook sdk.Action[sdk.EntityEvent], schema, id string) {
	t.Helper()
	in, _ := json.Marshal(sdk.EntityEvent{SchemaSlug: schema, ID: id})
	if _, err := guest.Handle(hook.Export(), in); err != nil {
		t.Fatalf("hook returned an error: %v", err)
	}
}

func TestRoomHooksIgnoreOtherSchemas(t *testing.T) {
	h := newFakeHost(t)
	for _, hook := range []sdk.Action[sdk.EntityEvent]{sdk.EntityCreated, sdk.EntityPublished, sdk.EntityUpdated} {
		fire(t, hook, "page", "x")
		fire(t, hook, roomSchema, "")
	}
	fire(t, sdk.EntityDeleted, "page", "x")
	if len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Errorf("calls %+v entities %+v", h.calls, h.entityCalls)
	}
}

func TestRoomUpdatedReadsAndUpserts(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn != sdk.FnEntitiesGet || a["id"] != "r1" {
			t.Errorf("%s %v", fn, a)
		}
		return `{"id":"r1","slug":"sea","name":"Sea","status":"published","attributes":{"max_adults":2}}`, nil
	}
	fire(t, sdk.EntityUpdated, roomSchema, "r1")
	c := h.dbCalls()
	if len(h.entityCalls) != 1 || len(c) != 1 || c[0].args[1] != false {
		t.Fatalf("entities %d, db %+v", len(h.entityCalls), c)
	}
}

func testRoomHookReadsAndUpserts(t *testing.T, hook sdk.Action[sdk.EntityEvent]) {
	h := newFakeHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn != sdk.FnEntitiesGet || a["id"] != "r1" {
			t.Errorf("%s %v", fn, a)
		}
		return `{"id":"r1","slug":"sea","name":"Sea","status":"published","attributes":{"max_adults":2}}`, nil
	}
	fire(t, hook, roomSchema, "r1")
	c := h.dbCalls()
	if len(h.entityCalls) != 1 || len(c) != 1 || c[0].args[1] != false {
		t.Fatalf("entities %d, db %+v", len(h.entityCalls), c)
	}
}

func TestRoomCreatedReadsAndUpserts(t *testing.T) { testRoomHookReadsAndUpserts(t, sdk.EntityCreated) }
func TestRoomPublishedReadsAndUpserts(t *testing.T) {
	testRoomHookReadsAndUpserts(t, sdk.EntityPublished)
}

func TestRoomDeletedDeactivatesWithoutRead(t *testing.T) {
	h := newFakeHost(t)
	fire(t, sdk.EntityDeleted, roomSchema, "r1")
	c := h.dbCalls()
	if len(c) != 1 || len(h.entityCalls) != 0 || c[0].args[0] != "r1" || !strings.Contains(c[0].sql, "active = false") {
		t.Fatalf("db %+v, entities %d", c, len(h.entityCalls))
	}
	if strings.Contains(c[0].sql, "DELETE") {
		t.Error("never delete")
	}
	assertGuardWords(t, c[0].sql)
}

func TestRoomHooksFailOpen(t *testing.T) {
	h := newFakeHost(t) // entities.get fails
	hooks := []sdk.Action[sdk.EntityEvent]{sdk.EntityCreated, sdk.EntityPublished, sdk.EntityUpdated}
	for _, hook := range hooks {
		fire(t, hook, roomSchema, "r1")
	}
	h.entities = func(string, map[string]any) (string, error) { return `{"id":"r1"}`, nil }
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	for _, hook := range hooks {
		fire(t, hook, roomSchema, "r1")
	}
	fire(t, sdk.EntityDeleted, roomSchema, "r1")
}

func TestSyncRoomsIfDueRunsOnClaim(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "rooms_synced_at") {
			assertGuardWords(t, c.sql)
			return "true", nil
		}
		return "null", nil
	}
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"id":"a","slug":"s","name":"N","status":"published"}],"next_cursor":null}`, nil
	}
	syncRoomsIfDue(pathBook)
	if len(h.entityCalls) != 1 || h.entityCalls[0].fn != sdk.FnEntitiesList || len(h.claimCalls) != 1 ||
		len(h.calls) != 1 || h.calls[0].args[1] != true {
		t.Fatalf("entities %+v, claims %+v, db %+v", h.entityCalls, h.claimCalls, h.calls)
	}
}

func TestSyncRoomsIfDueSkipsWhenFresh(t *testing.T) {
	for _, cell := range []string{"false", "null"} {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return cell, nil }
		syncRoomsIfDue(pathBook)
		if len(h.entityCalls) != 0 || len(h.claimCalls) != 1 || len(h.calls) != 0 {
			t.Errorf("%s: entities %+v, claims %+v, db %+v", cell, h.entityCalls, h.claimCalls, h.calls)
		}
	}
}

func TestSyncRoomsIfDueFailsOpen(t *testing.T) {
	h := newFakeHost(t) // entities.list fails
	h.settings = keysSettings
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "rooms_synced_at") {
			return "true", nil
		}
		return "null", nil
	}
	out, err := pageFilter(sdk.PageContext{Path: pathBook})
	if err != nil || len(out.Blocks) != 1 || len(h.entityCalls) != 1 {
		t.Fatalf("out %+v, err %v, entities %d", out, err, len(h.entityCalls))
	}
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if out, err = pageFilter(sdk.PageContext{Path: pathBook}); err != nil || len(out.Blocks) != 1 {
		t.Fatalf("claim error: %+v %v", out, err)
	}
}

func TestSyncRoomsIfDueOtherPaths(t *testing.T) {
	h := newFakeHost(t)
	h.settings = keysSettings
	for _, path := range []string{pathManage, pathCheckIn, pathCheckInDone, "/about"} {
		_, _ = pageFilter(sdk.PageContext{Path: path})
	}
	if n := len(h.claimCalls); n != 0 {
		t.Errorf("%d claims on other paths", n)
	}
	_, _ = pageFilter(sdk.PageContext{Path: pathConfirmed})
	if n := len(h.claimCalls); n != 1 {
		t.Errorf("claims on /book/confirmed = %d", n)
	}
}

func TestKeepHomeUnitsOnlyForHomes(t *testing.T) {
	h := newFakeHost(t)
	hotel := roomRow(roomEntry{ID: "r1", Slug: "double", Name: "Double", Status: "published"})
	if err := keepHomeUnits([]map[string]any{hotel, {"id": ""}}); err != nil || len(h.dbCalls()) != 0 {
		t.Fatalf("a hotel batch made db calls %+v (%v)", h.dbCalls(), err)
	}
	home := roomRow(roomEntry{ID: "h1", Slug: "cabin", Name: "Cabin", Status: "published", Attributes: map[string]any{"stay_kind": "entire_place"}})
	h.answer = func(call) (string, error) { return `{"created":0,"activated":0,"deactivated":1,"kept_busy":1}`, nil }
	if err := keepHomeUnits([]map[string]any{hotel, home}); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].args[0] != `["h1"]` {
		t.Fatalf("calls = %+v", c)
	}
	assertGuardWords(t, c[0].sql)
	if strings.Contains(strings.ToUpper(c[0].sql), "DELETE") {
		t.Error("units are never deleted")
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "future nights") {
		t.Errorf("logs = %q, want one kept-busy line", h.logs)
	}
}

func TestSyncRoomsKeepsHomeUnits(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"id":"h1","slug":"cabin","name":"Cabin","status":"published","attributes":{"stay_kind":"entire_place"}}],"next_cursor":null}`, nil
	}
	if err := syncRooms(); err != nil {
		t.Fatal(err)
	}
	if c := h.dbCalls(); len(c) != 2 || !strings.Contains(c[1].sql, "stay_units") {
		t.Fatalf("calls = %+v", c)
	}
}
