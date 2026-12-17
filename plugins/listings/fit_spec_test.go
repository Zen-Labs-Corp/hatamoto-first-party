package main

import (
	"strings"
	"testing"
)

func fitSpec(t *testing.T, filter map[string]any) searchSpec {
	t.Helper()
	return parseSpec(map[string]any{"filters": []any{filter}}, defaultSettings())
}

func TestFitSpecWithinDaysKeepsOptionsInRange(t *testing.T) {
	spec := fitSpec(t, map[string]any{"key": "f6", "kind": "within_days", "options": []any{1.0, 7.0, 0.0, 366.0, "x", 30.0}})
	if len(spec.Filters) != 1 {
		t.Fatalf("filters = %v", spec.Filters)
	}
	f := spec.Filters[0]
	var got []string
	for _, o := range f.Options {
		got = append(got, o.Text)
	}
	if len(got) != 3 || got[0] != "1" || got[1] != "7" || got[2] != "30" {
		t.Errorf("options = %v", got)
	}
	if f.Attr != "" {
		t.Errorf("attr = %q", f.Attr)
	}
	if spec := fitSpec(t, map[string]any{"key": "f6", "kind": "within_days", "options": []any{0.0, 400.0}}); len(spec.Filters) != 0 {
		t.Errorf("no valid option should drop the filter: %v", spec.Filters)
	}
	q := readQuery(map[string]string{"f6": "7"}, spec0(t, 7), nil)
	if q.Vals["f6"] != "7" {
		t.Errorf("vals = %v", q.Vals)
	}
	q = readQuery(map[string]string{"f6": "5"}, spec0(t, 7), nil)
	if len(q.Vals) != 0 {
		t.Errorf("unlisted value accepted: %v", q.Vals)
	}
}

func spec0(t *testing.T, days int) searchSpec {
	return fitSpec(t, map[string]any{"key": "f6", "kind": "within_days", "options": []any{1.0, float64(days)}})
}

func TestFitSpecRangeAtLeastNeedsBothAttrs(t *testing.T) {
	ok := fitSpec(t, map[string]any{"key": "f5", "kind": "range_at_least", "attr": "lo", "attr_max": "hi"})
	if len(ok.Filters) != 1 || ok.Filters[0].Attr != "lo" || ok.Filters[0].AttrMax != "hi" {
		t.Fatalf("filters = %+v", ok.Filters)
	}
	for name, f := range map[string]map[string]any{
		"no max":      {"key": "f5", "kind": "range_at_least", "attr": "lo"},
		"bad max":     {"key": "f5", "kind": "range_at_least", "attr": "lo", "attr_max": "a b"},
		"too deep":    {"key": "f5", "kind": "range_at_least", "attr": "lo", "attr_max": "a.b.c.d"},
		"no min":      {"key": "f5", "kind": "range_at_least", "attr_max": "hi"},
		"injected lo": {"key": "f5", "kind": "range_at_least", "attr": "lo'; --", "attr_max": "hi"},
	} {
		if spec := fitSpec(t, f); len(spec.Filters) != 0 {
			t.Errorf("%s: kept %+v", name, spec.Filters)
		}
	}
	q := readQuery(map[string]string{"f5": "40000"}, ok, nil)
	if q.Vals["f5"] != "40000" {
		t.Errorf("vals = %v", q.Vals)
	}
	q = readQuery(map[string]string{"f5": "abc"}, ok, nil)
	if len(q.Vals) != 0 {
		t.Errorf("text accepted: %v", q.Vals)
	}
}

func TestFitSpecMultiValidation(t *testing.T) {
	opts := []any{"uk", "eu", "us", "ca", "au", "nz", "jp", "in", "br"}
	f := map[string]any{"key": "type", "kind": "multi", "attr": "regions", "options": opts}
	spec := fitSpec(t, f)
	if len(spec.Filters) != 1 || spec.Filters[0].Kind != "multi" {
		t.Fatalf("type must honour multi: %+v", spec.Filters)
	}
	for v, want := range map[string]bool{
		"uk":                         true,
		"uk,eu":                      true,
		"uk,eu,us,ca,au,nz,jp,in":    true,
		"uk,eu,us,ca,au,nz,jp,in,br": false, // 9 values
		"uk,uk":                      false,
		"uk,xx":                      false,
		"":                           false,
	} {
		q := readQuery(map[string]string{"type": v}, spec, nil)
		if got := q.Vals["type"] == v && v != ""; got != want {
			t.Errorf("%q accepted = %v, want %v", v, got, want)
		}
	}
	for name, bad := range map[string]map[string]any{
		"auto":    {"key": "f1", "kind": "multi", "attr": "regions", "options": "auto"},
		"none":    {"key": "f1", "kind": "multi", "attr": "regions"},
		"no attr": {"key": "f1", "kind": "multi", "options": opts},
	} {
		if spec := fitSpec(t, bad); len(spec.Filters) != 0 {
			t.Errorf("%s: kept %+v", name, spec.Filters)
		}
	}
	if spec := fitSpec(t, map[string]any{"key": "f1", "kind": "multi", "attr": "regions", "options": []any{"a,b", "c"}}); len(spec.Filters) != 1 || len(spec.Filters[0].Options) != 1 {
		t.Errorf("a comma option must be dropped: %+v", spec.Filters)
	}
	// type without kind stays a plain select
	if spec := fitSpec(t, map[string]any{"key": "type", "attr": "kind", "options": []any{"a"}}); spec.Filters[0].Kind != "select" {
		t.Errorf("kind = %q", spec.Filters[0].Kind)
	}
}

func TestMultiChoicesStopAtTheCap(t *testing.T) {
	var opts []option
	var chosen []string
	for i := 0; i <= maxMultiValues; i++ {
		o := option{Text: string(rune('a' + i)), Label: string(rune('A' + i))}
		opts = append(opts, o)
		if i < maxMultiValues {
			chosen = append(chosen, o.Text)
		}
	}
	for _, c := range multiChoices(opts, strings.Join(chosen, ",")) {
		if n := len(strings.Split(c["v"].(string), ",")); n > maxMultiValues {
			t.Errorf("choice %v has %d values", c["l"], n)
		}
	}
}
