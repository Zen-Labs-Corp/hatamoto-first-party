package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func facetHost(t *testing.T, doc string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return doc, nil }
	return h
}

func facetSpecFor(t *testing.T, props map[string]any, vals map[string]string) (searchSpec, searchQuery, searchSQL) {
	t.Helper()
	s := defaultSettings()
	spec := parseSpec(props, s)
	q := readQuery(vals, spec, nil)
	return spec, q, buildSearch(spec, q, s, false)
}

func brandProps() map[string]any {
	return map[string]any{"filters": []any{fm("key", "f1", "attr", "brand", "options", "auto")}}
}

func TestLoadFacetsNoAutoMakesNoCall(t *testing.T) {
	h := newFakeHost(t)
	spec, _, b := facetSpecFor(t, map[string]any{"filters": []any{fm("key", "f1", "attr", "style", "options", []any{"semi"})}}, nil)
	if doc := loadFacets(spec, b); doc != nil {
		t.Errorf("doc = %v", doc)
	}
	if len(h.calls) != 0 || len(h.kvCalls) != 0 {
		t.Errorf("host calls: %d db, %d kv", len(h.calls), len(h.kvCalls))
	}
}

func TestLoadFacetsCachesUnfiltered(t *testing.T) {
	h := facetHost(t, `{"f1": [["Brand A", 3, null]]}`)
	spec, _, b := facetSpecFor(t, brandProps(), nil)
	if doc := loadFacets(spec, b); doc["f1"] == nil {
		t.Fatalf("doc = %v", doc)
	}
	if len(h.calls) != 1 || len(h.kvSets) != 1 || !strings.HasPrefix(h.kvSets[0], "facets_") {
		t.Fatalf("calls %d sets %v", len(h.calls), h.kvSets)
	}
	if doc := loadFacets(spec, b); doc["f1"] == nil || len(h.calls) != 1 {
		t.Errorf("second load hit the db: %d calls", len(h.calls))
	}
	bumpIndexVersion()
	loadFacets(spec, b)
	if len(h.calls) != 2 {
		t.Errorf("after a bump: %d db calls, want 2", len(h.calls))
	}
}

func TestLoadFacetsSkipsCacheOverCap(t *testing.T) {
	big := strings.Repeat("x", 40<<10)
	h := facetHost(t, `{"f1": [["`+big+`", 3, null]]}`)
	spec, _, b := facetSpecFor(t, brandProps(), nil)
	if doc := loadFacets(spec, b); doc["f1"] == nil {
		t.Fatalf("doc = %v", doc)
	}
	if len(h.kvSets) != 0 {
		t.Errorf("stored an oversize list: %v", h.kvSets)
	}
}

func TestLoadFacetsFilteredIsLiveWithoutKeys(t *testing.T) {
	h := facetHost(t, `{"f1": [["Brand A", 3, null]]}`)
	spec, _, b := facetSpecFor(t, map[string]any{"filters": []any{
		fm("key", "f1", "attr", "brand", "options", "auto"), fm("key", "f2", "attr", "year", "kind", "min")}},
		map[string]string{"f2": "2016"})
	if doc := loadFacets(spec, b); doc["f1"] == nil {
		t.Fatalf("doc = %v", doc)
	}
	if len(h.kvCalls) != 0 || len(h.calls) != 1 {
		t.Errorf("kv %d db %d", len(h.kvCalls), len(h.calls))
	}
}

func TestLoadFacetsFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("down") }
	spec, _, b := facetSpecFor(t, brandProps(), nil)
	if doc := loadFacets(spec, b); doc != nil {
		t.Errorf("doc = %v", doc)
	}
}

func TestApplyFacetsSelect(t *testing.T) {
	spec, q, _ := facetSpecFor(t, brandProps(), map[string]string{"f1": "Brand Z"})
	doc := map[string]json.RawMessage{"f1": json.RawMessage(`[["Brand A", 3, null], ["Brand B", 1, null], [7, 2, null], ["", 4, null]]`)}
	got := applyFacets(spec, q, doc).Filters[0].Options
	var labels []string
	for _, o := range got {
		labels = append(labels, o.Label)
	}
	want := "Brand A (3),Brand B (1),7 (2),Brand Z (0)"
	if strings.Join(labels, ",") != want {
		t.Errorf("labels = %v", labels)
	}
	if spec.Filters[0].Options != nil {
		t.Error("input spec mutated")
	}
	if got[2].Value != 7.0 || got[2].Text != "7" {
		t.Errorf("number option = %+v", got[2])
	}
}

func TestApplyFacetsDependentParent(t *testing.T) {
	spec, q, _ := facetSpecFor(t, map[string]any{"filters": []any{
		fm("key", "f1", "attr", "brand", "options", "auto"),
		fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f1", "option_text", "{v}")}}, nil)
	doc := map[string]json.RawMessage{"f2": json.RawMessage(`[["S1", 2, "Brand A"]]`)}
	o := applyFacets(spec, q, doc).Filters[1].Options
	if len(o) != 1 || o[0].Parent != "Brand A" || o[0].Label != "S1" {
		t.Errorf("options = %+v", o)
	}
}

func stepTexts(t *testing.T, kind, step string, lo, hi float64) []string {
	t.Helper()
	spec, q, _ := facetSpecFor(t, map[string]any{"filters": []any{
		fm("key", "f1", "attr", "size", "kind", kind, "options", "auto", "step", step)}}, nil)
	raw, _ := json.Marshal(map[string]float64{"lo": lo, "hi": hi})
	var out []string
	for _, o := range applyFacets(spec, q, map[string]json.RawMessage{"f1": raw}).Filters[0].Options {
		out = append(out, o.Text)
	}
	return out
}

func TestApplyFacetsSteps(t *testing.T) {
	if got := strings.Join(stepTexts(t, "max", "10000", 3200, 98000), ","); got != "10000,20000,30000,40000,50000,60000,70000,80000,90000,100000" {
		t.Errorf("max steps = %s", got)
	}
	if got := strings.Join(stepTexts(t, "min", "10000", 3200, 98000), ","); got != "0,10000,20000,30000,40000,50000,60000,70000,80000,90000" {
		t.Errorf("min steps = %s", got)
	}
	if got := stepTexts(t, "max", "1", 1, 10000); len(got) > maxAutoOptions || len(got) < 100 {
		t.Errorf("%d steps", len(got))
	}
	if got := stepTexts(t, "min", "0.5", -4, 1.2); strings.Join(got, ",") != "0,0.5,1" {
		t.Errorf("clamped steps = %v", got)
	}
}

func TestStepLabelThousands(t *testing.T) {
	if got := groupThousands("1234567.5", ","); got != "1,234,567.5" {
		t.Errorf("got %s", got)
	}
	if got := groupThousands("123", ","); got != "123" {
		t.Errorf("got %s", got)
	}
}

func TestDropOrphans(t *testing.T) {
	props := map[string]any{"filters": []any{
		fm("key", "f1", "attr", "brand", "options", "auto"),
		fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f1")}}
	vals := map[string]string{"f1": "Brand A", "f2": "Series B"}
	h := facetHost(t, `{"f2": false}`)
	spec, q, b := facetSpecFor(t, props, vals)
	if !dropOrphans(spec, &q, b) || q.Vals["f2"] != "" || q.Vals["f1"] != "Brand A" {
		t.Errorf("vals = %v", q.Vals)
	}
	h = facetHost(t, `{"f2": true}`)
	spec, q, b = facetSpecFor(t, props, vals)
	if dropOrphans(spec, &q, b) || q.Vals["f2"] == "" {
		t.Errorf("kept pair dropped: %v", q.Vals)
	}
	h.answer = func(call) (string, error) { return "", errors.New("down") }
	if dropOrphans(spec, &q, b) || q.Vals["f2"] == "" {
		t.Errorf("host error dropped a value: %v", q.Vals)
	}
	n := len(h.calls)
	spec, q, b = facetSpecFor(t, props, map[string]string{"f1": "Brand A"})
	dropOrphans(spec, &q, b)
	if len(h.calls) != n {
		t.Error("host call without a child value")
	}
}

func failFacetDB(h *fakeHost) {
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
}

func TestLoadFacetsStaleOnError(t *testing.T) {
	h := facetHost(t, `{"f1": [["Brand A", 3, null]]}`)
	spec, _, b := facetSpecFor(t, brandProps(), nil)
	loadFacets(spec, b)
	bumpIndexVersion()
	sets := len(h.kvSets)
	failFacetDB(h)
	if doc := loadFacets(spec, b); doc["f1"] == nil {
		t.Fatalf("doc = %v, want the stale list", doc)
	}
	if len(h.kvSets) != sets {
		t.Errorf("kv sets %d -> %d", sets, len(h.kvSets))
	}
}

func TestLoadFacetsLiveFallsBackToBaseList(t *testing.T) {
	h := facetHost(t, `{"f1": [["Brand A", 3, null]]}`)
	props := map[string]any{"filters": []any{
		fm("key", "f1", "attr", "brand", "options", "auto"), fm("key", "f2", "attr", "year", "kind", "min")}}
	spec, _, base := facetSpecFor(t, props, nil)
	loadFacets(spec, base)
	sets := len(h.kvSets)
	spec, _, b := facetSpecFor(t, props, map[string]string{"f2": "2016"})
	failFacetDB(h)
	if doc := loadFacets(spec, b); doc["f1"] == nil {
		t.Fatalf("doc = %v, want the base list", doc)
	}
	if len(h.kvSets) != sets {
		t.Errorf("kv sets %d -> %d", sets, len(h.kvSets))
	}
}

func TestLoadFacetsErrorWithoutCacheIsNil(t *testing.T) {
	h := newFakeHost(t)
	failFacetDB(h)
	spec, _, b := facetSpecFor(t, brandProps(), nil)
	if doc := loadFacets(spec, b); doc != nil {
		t.Errorf("doc = %v", doc)
	}
}
