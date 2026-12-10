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
