package main

import (
	"encoding/json"
	"fmt"
	"testing"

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
