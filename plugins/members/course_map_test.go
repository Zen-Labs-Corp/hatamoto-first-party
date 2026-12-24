package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// courseFixture answers entities.list from lists keyed by schema and records
// the upsert statements; everything else goes to the fake host.
type courseFixture struct {
	h       *fakeHost
	lists   map[string][]map[string]any
	listErr error
	listed  []string
	upserts [][]any
	unpub   []any
}

func newCourseFixture(t *testing.T) *courseFixture {
	f := &courseFixture{h: newFakeHost(t), lists: map[string][]map[string]any{}}
	f.h.db[sqlCourseUpsert] = func(a []any) (string, int64, error) {
		f.upserts = append(f.upserts, a)
		return "", 1, nil
	}
	f.h.db[sqlCourseUnpublishOthers] = func(a []any) (string, int64, error) {
		f.unpub = a
		return "", 0, nil
	}
	f.h.db[sqlStartPlanned] = func([]any) (string, int64, error) { return "", 0, nil }
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return inner(fn, args, out)
		}
		m := args.(map[string]any)
		schema := m["schema_slug"].(string)
		f.listed = append(f.listed, schema)
		if f.listErr != nil {
			return f.listErr
		}
		return jsonInto(mustJSON(map[string]any{"items": f.lists[schema], "next_cursor": nil}), out)
	}
	t.Cleanup(func() { callHost = inner })
	return f
}

func lessonItem(parent string, preview bool) map[string]any {
	return map[string]any{"id": "l-" + parent, "parent_id": parent, "attributes": map[string]any{"preview": preview}}
}

func TestCourseMapIgnoresOtherSchemas(t *testing.T) {
	f := newCourseFixture(t)
	courseEntityEvent(sdk.EntityEvent{ID: "p1", SchemaSlug: "post"})
	if len(f.h.calls) != 0 {
		t.Fatalf("%d host calls for a post", len(f.h.calls))
	}
}

func TestCourseMapModeOffListsNothing(t *testing.T) {
	f := newCourseFixture(t)
	f.h.settings = `{"courses_enabled":"off"}`
	courseEntityEvent(sdk.EntityEvent{ID: "c1", SchemaSlug: "course"})
	if len(f.listed) != 0 || len(f.upserts) != 0 {
		t.Fatalf("listed %v upserts %v", f.listed, f.upserts)
	}
}

func TestCourseMapSyncUpsertsCountsAndFlag(t *testing.T) {
	f := newCourseFixture(t)
	f.lists["course"] = []map[string]any{{"id": "c1", "slug": "basics", "name": "Basics"}}
	f.lists["lesson"] = []map[string]any{lessonItem("c1", true), lessonItem("c1", false), lessonItem("c1", false), lessonItem("other", true)}
	courseEntityEvent(sdk.EntityEvent{ID: "c1", SchemaSlug: "course"})
	if len(f.upserts) != 1 {
		t.Fatalf("upserts %v", f.upserts)
	}
	a := f.upserts[0]
	if a[0] != "c1" || a[1] != "basics" || a[2] != "basics" || a[3] != "Basics" || a[4] != float64(3) || a[5] != float64(1) {
		t.Fatalf("upsert args %v", a)
	}
	if f.unpub[0] != `["c1"]` {
		t.Fatalf("unpublish args %v", f.unpub)
	}
	if f.h.kv[coursesOnKey] != "1" {
		t.Fatal("flag not set")
	}
	if strings.Contains(sqlCourseUpsert, "key = excluded") || strings.Contains(sqlCourseUpsert, "slug = excluded") {
		t.Fatal("key and slug must stay fixed after the first insert")
	}
}

func TestCourseMapNoCourseLeftClearsFlag(t *testing.T) {
	f := newCourseFixture(t)
	f.h.kv[coursesOnKey] = "1"
	courseEntityEvent(sdk.EntityEvent{ID: "c1", SchemaSlug: "course"})
	if len(f.upserts) != 0 || f.unpub[0] != `[]` {
		t.Fatalf("upserts %v unpublish %v", f.upserts, f.unpub)
	}
	if _, ok := f.h.kv[coursesOnKey]; ok {
		t.Fatal("flag kept")
	}
}

func TestCourseKey(t *testing.T) {
	long := strings.Repeat("a", 34)
	for slug, wantSlug := range map[string]bool{"basics": true, "a-b": true, "Bad": false, "": false, "a--b": false, long: false, strings.Repeat("a", 33): true} {
		got := courseKey(slug, "id1")
		if wantSlug && got != slug {
			t.Errorf("%q -> %q, want the slug", slug, got)
		}
		if !wantSlug && (len(got) != 9 || got[0] != 'c') {
			t.Errorf("%q -> %q, want c+8 hex", slug, got)
		}
		if !tierSlugRe.MatchString("course-" + got) {
			t.Errorf("course-%s fails tierSlugRe", got)
		}
	}
	if courseKey("Bad", "id1") != courseKey("Bad", "id1") || courseKey("Bad", "id1") == courseKey("Bad", "id2") {
		t.Error("fallback key is not a stable function of the id")
	}
}

func TestCourseMapListErrorWritesNothing(t *testing.T) {
	f := newCourseFixture(t)
	f.listErr = errors.New("down")
	courseEntityEvent(sdk.EntityEvent{ID: "c1", SchemaSlug: "lesson"})
	if len(f.upserts) != 0 || f.unpub != nil || len(f.h.logs) == 0 {
		t.Fatalf("upserts %v unpublish %v logs %v", f.upserts, f.unpub, f.h.logs)
	}
	// The newsletter path still runs and the event never errors.
	if err := handleEntityPublished(sdk.EntityEvent{ID: "p1", SchemaSlug: "post"}); err != nil {
		t.Fatal(err)
	}
}

func TestCourseMapKeyConflictRetriesWithIDKey(t *testing.T) {
	f := newCourseFixture(t)
	f.lists["course"] = []map[string]any{{"id": "c2", "slug": "basics", "name": "Basics 2"}}
	n := 0
	f.h.db[sqlCourseUpsert] = func(a []any) (string, int64, error) {
		f.upserts = append(f.upserts, a)
		if n++; n == 1 {
			return "", 0, errors.New("duplicate key")
		}
		return "", 1, nil
	}
	if err := courseSync(); err != nil {
		t.Fatal(err)
	}
	if len(f.upserts) != 2 || f.upserts[0][1] != "basics" || f.upserts[1][1] != courseFallbackKey("c2") {
		t.Fatalf("upserts %v", f.upserts)
	}
}
