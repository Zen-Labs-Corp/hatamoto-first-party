package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestFitAlertSnapshotRoundTrip(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(map[string]any{"filters": []any{
		map[string]any{"key": "type", "kind": "multi", "attr": "regions.list", "label": "Regions", "options": []any{"uk", 2.0, "us"}},
		map[string]any{"key": "f5", "kind": "range_at_least", "attr": "lo", "attr_max": "hi", "label": "Salary"},
		map[string]any{"key": "f6", "kind": "within_days", "label": "Posted", "options": []any{1.0, 7.0}},
	}}, s)
	q := readQuery(map[string]string{"type": "uk,2", "f5": "40000", "f6": "7"}, spec, nil)
	if len(q.Vals) != 3 {
		t.Fatalf("vals = %v", q.Vals)
	}
	a := snapshot("/jobs", spec, q, nil, s)
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back alertFilters
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.V != alertSnapshotV {
		t.Errorf("v = %d", back.V)
	}
	spec2, q2 := back.spec()
	w1, a1 := alertWhere(spec, q, s)
	w2, a2 := alertWhere(spec2, q2, s)
	if w1 != w2 || !reflect.DeepEqual(a1, a2) {
		t.Errorf("conditions differ after the round trip:\n%s %v\n%s %v", w1, a1, w2, a2)
	}
	for _, want := range []string{"Uk, 2", "40000+ salary", "last 7 days"} {
		if !contains(a.Title, want) {
			t.Errorf("title %q lacks %q", a.Title, want)
		}
	}
}

func TestFitAlertOldSnapshotStillParses(t *testing.T) {
	old := `{"v":1,"path":"/p","title":"x","filters":[{"key":"f1","attr":"beds","kind":"select","value":3}],"fixed":{},"q":{"f1":"3"},"iat":1}`
	var a alertFilters
	if err := json.Unmarshal([]byte(old), &a); err != nil {
		t.Fatal(err)
	}
	spec, q := a.spec()
	if len(spec.Filters) != 1 || q.Vals["f1"] != "3" {
		t.Errorf("spec = %+v q = %v", spec.Filters, q.Vals)
	}
}

func TestFitAlertDropsBrokenNewKinds(t *testing.T) {
	a := alertFilters{V: 1, Fixed: map[string][]any{}, Q: map[string]string{"f5": "1", "type": "a,b"},
		Filters: []alertFilter{
			{Key: "f5", Attr: "lo", Kind: "range_at_least", AttrMax: "bad name"},
			{Key: "type", Attr: "r", Kind: "multi", Values: []any{"a"}},
		}}
	spec, q := a.spec()
	if len(spec.Filters) != 0 || len(q.Vals) != 0 {
		t.Errorf("kept %+v %v", spec.Filters, q.Vals)
	}
}

func TestFitAlertTitleWithinOneDayIsSingular(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(map[string]any{"filters": []any{
		map[string]any{"key": "f6", "kind": "within_days", "label": "Posted", "options": []any{1.0, 7.0}},
	}}, s)
	a := snapshot("/jobs", spec, readQuery(map[string]string{"f6": "1"}, spec, nil), nil, s)
	if !contains(a.Title, "last day") || contains(a.Title, "1 days") {
		t.Errorf("title = %q", a.Title)
	}
}
