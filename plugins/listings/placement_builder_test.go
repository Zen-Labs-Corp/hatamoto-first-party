package main

import (
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func brow(id string) builderRow {
	return builderRow{searchRow: searchRow{ID: id}}
}

func rowIDs(rows []builderRow) []string {
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestPlaceFirstOrderAndLimit(t *testing.T) {
	organic := []builderRow{brow("a"), brow("b"), brow("c"), brow("d")}
	rows, placed := placeFirst([]builderRow{brow("c"), brow("x")}, organic, 4)
	if got := rowIDs(rows); !slices.Equal(got, []string{"c", "x", "a", "b"}) || !placed["c"] || !placed["x"] || placed["a"] {
		t.Errorf("rows = %v placed = %v", got, placed)
	}
	rows, _ = placeFirst([]builderRow{brow("c")}, organic, 2)
	if got := rowIDs(rows); !slices.Equal(got, []string{"c", "a"}) {
		t.Errorf("limit 2 = %v", got)
	}
	rows, _ = placeFirst(nil, organic, 3)
	if got := rowIDs(rows); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("no placements = %v", got)
	}
}

// placedBuilderHost answers by_ref organic rows and the placement select.
func placedBuilderHost(t *testing.T, placed string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "lst_placements") {
			if placed == "" {
				return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
			}
			return placed, nil
		}
		return builderRowsJSON, nil
	}
	return h
}

func byRef(t *testing.T, params map[string]any) sdk.BuilderDataResult {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	params["entry"] = "c1"
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "q", Source: "ext.listings.by_ref", Params: params}}})
	return got.Results[0]
}

const placedBuilderRows = `[{"id":"e2","name":"Flat 2","status":"available","price_minor":10000,"currency":"GBP","path":"/p2","photo":"","area_id":"","market":"rent","listed_at":"2026-11-01T10:00:00+00:00"}]`

func titles(r sdk.BuilderDataResult) []string {
	var out []string
	for _, it := range r.Items {
		out = append(out, it.Title)
	}
	return out
}

func TestBuilderByRefPlacesFirst(t *testing.T) {
	h := placedBuilderHost(t, placedBuilderRows)
	res := byRef(t, nil)
	if got := titles(res); !slices.Equal(got, []string{"Flat 2", "Seaview House"}) {
		t.Fatalf("titles = %v", got)
	}
	if res.Items[0].Attrs["placement"] != "Featured · paid placement" || res.Items[1].Attrs["placement"] != "" {
		t.Errorf("placement attrs = %v / %v", res.Items[0].Attrs, res.Items[1].Attrs)
	}
	if !strings.HasPrefix(res.Items[0].Excerpt, featuredLabel) || strings.Contains(res.Items[1].Excerpt, featuredLabel) {
		t.Errorf("excerpts = %q / %q", res.Items[0].Excerpt, res.Items[1].Excerpt)
	}
	if len(res.Items[0].Attrs) > sdk.MaxBuilderDataAttrs {
		t.Errorf("%d attrs", len(res.Items[0].Attrs))
	}
	n := 0
	for _, c := range h.calls {
		if strings.Contains(c.sql, "lst_placements") {
			n++
			assertGuardWords(t, c.sql)
			if !slices.Contains(c.args, any("c1")) || !strings.Contains(c.sql, "scope_kind <> 'site'") {
				t.Errorf("scope c1 / non-site kinds missing: %v\n%s", c.args, c.sql)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d placement selects, want 1", n)
	}
	if res := byRef(t, map[string]any{"limit": 1.0}); len(res.Items) > 1 {
		t.Errorf("limit 1 gave %d items", len(res.Items))
	}
}

func TestBuilderPlacedFirstOffAndOtherSources(t *testing.T) {
	h := placedBuilderHost(t, placedBuilderRows)
	res := byRef(t, map[string]any{"placed_first": "0"})
	if got := titles(res); !slices.Equal(got, []string{"Seaview House", "Flat 2"}) {
		t.Errorf("placed_first off: %v", got)
	}
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "q", Source: "ext.listings.latest"}, {ID: "r", Source: "ext.listings.by_area", Params: map[string]any{"entry": "a1"}}}})
	if len(got.Results) != 2 {
		t.Fatalf("results = %+v", got.Results)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "lst_placements") {
			t.Errorf("placement select without placed by_ref: %s", c.sql)
		}
	}
}

func TestBuilderPlacedErrorKeepsOrganic(t *testing.T) {
	h := placedBuilderHost(t, "")
	res := byRef(t, nil)
	if got := titles(res); !slices.Equal(got, []string{"Seaview House", "Flat 2"}) {
		t.Errorf("titles = %v", got)
	}
	if res.Items[0].Attrs["placement"] != "" {
		t.Errorf("placement attr on organic row")
	}
	if len(h.logs) == 0 {
		t.Error("the failure left no log line")
	}
}
