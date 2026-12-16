package main

import (
	"fmt"
	"testing"

	"hatamoto.dev/sdk"
)

// TestPGHooksKeepTheIndex drives the entity hooks against a real database and
// checks that lst_entries holds exactly the published set.
func TestPGHooksKeepTheIndex(t *testing.T) {
	e := openPG(t)
	store := map[string]map[string]any{}
	for _, id := range []string{"a", "b", "c"} {
		store[id] = map[string]any{"id": id, "schema_slug": "listing", "name": "Entry " + id, "status": "published",
			"attributes": map[string]any{"price": 100.0, "status": "for_sale"}}
	}
	store["d"] = map[string]any{"id": "d", "schema_slug": "listing", "name": "Entry d", "status": "draft"}
	e.entities = func(fn string, args map[string]any) (any, error) {
		if fn != sdk.FnEntitiesGet {
			return nil, fmt.Errorf("unexpected %s", fn)
		}
		id, _ := args["id"].(string)
		ent, ok := store[id]
		if !ok {
			return nil, &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
		}
		return ent, nil
	}
	total := func() int64 { return count(t, e, `SELECT count(*) FROM lst_entries`) }
	status := func(id string) string {
		ent := store[id]
		s, _ := ent["status"].(string)
		return s
	}

	for _, id := range []string{"a", "b", "c", "d"} {
		fire(t, sdk.EntityCreated, event(id, "listing", status(id)))
	}
	if n := total(); n != 3 {
		t.Fatalf("after create: %d rows, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'd'`); n != 0 {
		t.Error("draft entry was indexed")
	}

	store["b"]["status"] = "draft" // unpublish
	fire(t, sdk.EntityUpdated, event("b", "listing", "draft"))
	if n := total(); n != 2 {
		t.Fatalf("after unpublish: %d rows, want 2", n)
	}

	store["b"]["status"] = "published" // republish
	fire(t, sdk.EntityPublished, event("b", "listing", "published"))
	if n := total(); n != 3 {
		t.Fatalf("after republish: %d rows, want 3", n)
	}

	store["d"]["status"] = "published" // a draft gets published
	fire(t, sdk.EntityPublished, event("d", "listing", "published"))
	if n := total(); n != 4 {
		t.Fatalf("after publishing d: %d rows, want 4", n)
	}

	delete(store, "a")
	fire(t, sdk.EntityDeleted, event("a", "listing", "published"))
	if n := total(); n != 3 {
		t.Fatalf("after delete: %d rows, want 3", n)
	}
	// An update whose entity vanished before the read removes the row.
	delete(store, "c")
	fire(t, sdk.EntityUpdated, event("c", "listing", "published"))
	if n := total(); n != 2 {
		t.Fatalf("after not_found: %d rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id IN ('b','d') AND price_minor = 10000 AND status = 'for_sale'`); n != 1 {
		t.Errorf("row content wrong: %d", n)
	}
	// Other content types never produce a row.
	fire(t, sdk.EntityCreated, event("x", "article", "published"))
	if n := total(); n != 2 {
		t.Fatalf("article indexed: %d rows", n)
	}
}

// TestPGHookMarksReindexForReferencedEntries: a change to an entity that rows
// reference (a category or an area, not indexed itself) restarts the next
// reconcile pass; an unreferenced entity does not.
func TestPGHookMarksReindexForReferencedEntries(t *testing.T) {
	e := openPG(t)
	if err := upsertRows([]entryRow{{EntityID: "l1", SchemaSlug: "listing", Name: "L", Version: 1, LocationPrecision: "area",
		Facets: map[string]any{}, Refs: []string{"cat1"}, Ancestors: []string{"top1"}}}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"cat1": true, "top1": true, "other": false} {
		delete(e.kv, keyRequested)
		fire(t, sdk.EntityUpdated, event(id, "category", "published"))
		if _, got := e.kv[keyRequested]; got != want {
			t.Errorf("%s: backfill_requested set = %v, want %v", id, got, want)
		}
	}
	delete(e.kv, keyRequested)
	fire(t, sdk.EntityUpdated, event("bad id", "category", "published"))
	if _, got := e.kv[keyRequested]; got {
		t.Error("an id that is not a valid entry id set the mark")
	}
}

// TestPGHookIndexesRefs: the entity hook stores refs, ancestors, search text
// and the schema type of a published entry.
func TestPGHookIndexesRefs(t *testing.T) {
	e := openPG(t)
	store := map[string]map[string]any{
		"l1": {"id": "l1", "schema_slug": "listing", "name": "L", "status": "published", "version": 1.0, "attributes": map[string]any{"categories": []any{"c1"}, "area": "a2", "summary": "Warm rolls"}},
		"c1": {"id": "c1", "name": "Bakery", "status": "published", "attributes": map[string]any{"schema_type": "Bakery"}},
		"a2": {"id": "a2", "name": "Two", "status": "published", "parent_id": "a1"},
		"a1": {"id": "a1", "name": "One", "status": "published"},
	}
	e.entities = func(fn string, args map[string]any) (any, error) {
		id, _ := args["id"].(string)
		ent, ok := store[id]
		if fn != sdk.FnEntitiesGet || !ok {
			return nil, &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
		}
		return ent, nil
	}
	fire(t, sdk.EntityPublished, event("l1", "listing", "published"))
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'l1' AND refs = ARRAY['c1','a2'] AND ancestors = ARRAY['a1'] AND search_text = 'Warm rolls Bakery' AND ld->>'type' = 'Bakery'`); n != 1 {
		t.Fatal("refs, ancestors, search_text or ld not stored")
	}
}
