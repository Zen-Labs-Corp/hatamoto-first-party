package main

import (
	"fmt"
	"slices"
	"testing"
)

// fitFixture: e1..e5 with salary ranges, regions and ages.
func fitFixture(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPG(t)
	facets := []map[string]any{
		{"lo": 30000.0, "hi": 45000.0, "where": "uk", "regions": []any{"uk", "eu"}}, // e1: max reaches 40000
		{"lo": 50000.0, "where": "us", "regions": []any{"us"}},                      // e2: no max, min reaches
		{"lo": 20000.0, "hi": 39000.0, "where": "eu", "regions": []any{"eu"}},       // e3: max below
		{"lo": 10000.0, "where": "uk", "regions": []any{"uk"}},                      // e4: no max, min below
		{"lo": "x", "hi": "y", "where": "uk", "regions": []any{"ca"}},               // e5: not numbers
	}
	var rows []entryRow
	for i, f := range facets {
		rows = append(rows, entryRow{
			EntityID: fmt.Sprintf("e%d", i+1), SchemaSlug: "listing", Status: "open", Currency: "GBP",
			LocationPrecision: "area", Name: fmt.Sprintf("Entry %d", i+1), Version: 1, Path: fmt.Sprintf("/entries/e%d", i+1),
			Facets: f,
		})
	}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE lst_entries SET listed_at = now() - (entity_id = 'e1')::int * interval '10 days'
		- (entity_id = 'e2')::int * interval '2 days' - (entity_id = 'e3')::int * interval '12 hours'`)
	return e
}

func fitIDs(t *testing.T, filter map[string]any, vals map[string]string) []string {
	t.Helper()
	ids, _, _ := runSearch(t, map[string]any{"filters": []any{filter}, "sort": map[string]any{"options": []any{"newest"}}}, vals)
	slices.Sort(ids)
	return ids
}

func TestFitPGRangeAtLeast(t *testing.T) {
	fitFixture(t)
	f := map[string]any{"key": "f5", "kind": "range_at_least", "attr": "lo", "attr_max": "hi"}
	got := fitIDs(t, f, map[string]string{"f5": "40000"})
	if !slices.Equal(got, []string{"e1", "e2"}) {
		t.Errorf("ids = %v, want [e1 e2]", got)
	}
}

func TestFitPGWithinDays(t *testing.T) {
	fitFixture(t)
	f := map[string]any{"key": "f6", "kind": "within_days", "options": []any{1.0, 7.0, 30.0}}
	for v, want := range map[string][]string{
		"1":  {"e3", "e4", "e5"},
		"7":  {"e2", "e3", "e4", "e5"},
		"30": {"e1", "e2", "e3", "e4", "e5"},
	} {
		if got := fitIDs(t, f, map[string]string{"f6": v}); !slices.Equal(got, want) {
			t.Errorf("within %s days = %v, want %v", v, got, want)
		}
	}
}

func TestFitPGMulti(t *testing.T) {
	fitFixture(t)
	scalar := map[string]any{"key": "f1", "kind": "multi", "attr": "where", "options": []any{"uk", "eu", "us"}}
	if got := fitIDs(t, scalar, map[string]string{"f1": "eu,us"}); !slices.Equal(got, []string{"e2", "e3"}) {
		t.Errorf("scalar attr = %v", got)
	}
	array := map[string]any{"key": "type", "kind": "multi", "attr": "regions", "options": []any{"uk", "eu", "us", "ca"}}
	if got := fitIDs(t, array, map[string]string{"type": "us,ca"}); !slices.Equal(got, []string{"e2", "e5"}) {
		t.Errorf("array attr us,ca = %v", got)
	}
	if got := fitIDs(t, array, map[string]string{"type": "eu"}); !slices.Equal(got, []string{"e1", "e3"}) {
		t.Errorf("array attr eu = %v", got)
	}
}
