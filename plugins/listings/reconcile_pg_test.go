package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// TestPGReconcileRepairsTheIndex checks a full pass on a real database: a row
// whose create event was dropped is added, a row whose delete event was dropped
// is removed, and a row a hook wrote during the pass survives the sweep.
func TestPGReconcileRepairsTheIndex(t *testing.T) {
	e := openPG(t)
	entry := func(id string, price float64) map[string]any {
		return map[string]any{"id": id, "schema_slug": "listing", "name": "Entry " + id, "status": "published",
			"attributes": map[string]any{"price": price, "status": "for_sale"}}
	}
	store := map[string]map[string]any{"a": entry("a", 100), "b": entry("b", 100), "c": entry("c", 100)}
	listed := []string{"a", "c", "d"} // b's delete and d's create were dropped
	e.entities = func(fn string, args map[string]any) (any, error) {
		switch fn {
		case sdk.FnEntitiesGet:
			id, _ := args["id"].(string)
			ent, ok := store[id]
			if !ok {
				return nil, &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
			}
			return ent, nil
		case sdk.FnEntitiesList:
			// An entry published while the pass runs, after it began.
			store["e"] = entry("e", 100)
			fire(t, sdk.EntityPublished, event("e", "listing", "published"))
			items := []map[string]any{}
			for _, id := range listed {
				items = append(items, entry(id, 100))
			}
			return map[string]any{"items": items, "next_cursor": nil}, nil
		}
		return nil, fmt.Errorf("unexpected %s", fn)
	}
	for _, id := range []string{"a", "b", "c"} {
		fire(t, sdk.EntityCreated, event(id, "listing", "published"))
	}
	delete(store, "b")
	store["d"] = entry("d", 100)

	maintain(t)

	for id, want := range map[string]int64{"a": 1, "b": 0, "c": 1, "d": 1, "e": 1} {
		if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = $1`, id); n != want {
			t.Errorf("row %s: count %d, want %d", id, n, want)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries`); n != 4 {
		t.Errorf("rows = %d, want 4", n)
	}
	var st passState
	if err := json.Unmarshal(e.kv[keyCursor], &st); err != nil || st.Active || st.LastCompleteAt == "" {
		t.Fatalf("pass state = %s (%v)", e.kv[keyCursor], err)
	}
}

// TestPGReconcileKeepsPriceHistory checks the price rule under repeated
// passes: a re-upsert with the same price changes neither history column, a new
// price sets them, and the next pass leaves them again.
func TestPGReconcileKeepsPriceHistory(t *testing.T) {
	e := openPG(t)
	price := 100.0
	e.entities = func(fn string, args map[string]any) (any, error) {
		if fn != sdk.FnEntitiesList {
			return nil, fmt.Errorf("unexpected %s", fn)
		}
		return map[string]any{"items": []map[string]any{{"id": "a", "schema_slug": "listing", "name": "Entry a", "status": "published",
			"attributes": map[string]any{"price": price}}}, "next_cursor": nil}, nil
	}
	hist := func() (prev, changed int64) {
		prev = count(t, e, `SELECT count(*) FROM lst_entries WHERE previous_price_minor IS NOT NULL`)
		changed = count(t, e, `SELECT count(*) FROM lst_entries WHERE price_changed_at IS NOT NULL`)
		return
	}
	maintain(t)
	maintain(t)
	if p, c := hist(); p != 0 || c != 0 {
		t.Fatalf("history after unchanged passes: %d %d", p, c)
	}
	price = 120
	maintain(t)
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE previous_price_minor = 10000 AND price_minor = 12000 AND price_changed_at IS NOT NULL`); n != 1 {
		t.Fatalf("history after a price change: %d", n)
	}
	seed(t, e, `UPDATE lst_entries SET price_changed_at = '2020-01-01T00:00:00Z'`)
	maintain(t)
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE previous_price_minor = 10000 AND price_changed_at = '2020-01-01T00:00:00Z'`); n != 1 {
		t.Fatalf("history changed by a re-upsert: %d", n)
	}
}

// refStore is a small tree for the reference tests: entry l1 sits in area a2
// (child of a1) and in category c1.
func refStore() map[string]map[string]any {
	return map[string]map[string]any{
		"l1": {"id": "l1", "schema_slug": "listing", "name": "L", "status": "published", "version": 1.0,
			"attributes": map[string]any{"categories": []any{"c1"}, "area": "a2", "summary": "Warm rolls"}},
		"c1": {"id": "c1", "name": "Bakery", "status": "published", "attributes": map[string]any{"schema_type": "Bakery"}},
		"a2": {"id": "a2", "name": "Two", "status": "published", "parent_id": "a1"},
		"a1": {"id": "a1", "name": "One", "status": "published"},
	}
}

// TestPGReconcileFillsRefs: a pass stores refs, ancestors, search text and
// the schema type, and leaves the rating columns and claimed alone.
func TestPGReconcileFillsRefs(t *testing.T) {
	e := openPG(t)
	store := refStore()
	e.entities = func(fn string, args map[string]any) (any, error) {
		switch fn {
		case sdk.FnEntitiesList:
			return map[string]any{"items": []map[string]any{store["l1"]}, "next_cursor": nil}, nil
		case sdk.FnEntitiesGet:
			id, _ := args["id"].(string)
			if ent, ok := store[id]; ok {
				return ent, nil
			}
		}
		return nil, &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
	}
	maintain(t)
	seed(t, e, `UPDATE lst_entries SET rating_avg = 4.5, rating_count = 7, claimed = true WHERE entity_id = 'l1'`)
	maintain(t)
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'l1' AND refs = ARRAY['c1','a2'] AND ancestors = ARRAY['a1'] AND search_text = 'Warm rolls Bakery' AND ld->>'type' = 'Bakery' AND rating_avg = 4.5 AND rating_count = 7 AND claimed`); n != 1 {
		t.Fatal("row not as expected after two passes")
	}
}

// TestPGReconcileWritesNothingPastTheDeadline: a page whose references cannot
// all be resolved before the deadline is not written and the pass stays open.
func TestPGReconcileWritesNothingPastTheDeadline(t *testing.T) {
	e := openPG(t)
	store := refStore()
	clock := now()
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) } })
	e.entities = func(fn string, args map[string]any) (any, error) {
		switch fn {
		case sdk.FnEntitiesList:
			return map[string]any{"items": []map[string]any{store["l1"]}, "next_cursor": nil}, nil
		case sdk.FnEntitiesGet:
			clock = clock.Add(passBudget) // the first reference read uses the whole budget
			id, _ := args["id"].(string)
			if ent, ok := store[id]; ok {
				return ent, nil
			}
		}
		return nil, &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
	}
	maintain(t)
	if n := count(t, e, `SELECT count(*) FROM lst_entries`); n != 0 {
		t.Fatalf("%d rows written past the deadline", n)
	}
	var st passState
	if err := json.Unmarshal(e.kv[keyCursor], &st); err != nil || !st.Active || st.Cursor != "" || st.SlugIdx != 0 {
		t.Fatalf("pass state = %s (%v)", e.kv[keyCursor], err)
	}
}
