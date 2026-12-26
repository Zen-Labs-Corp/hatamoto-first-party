package main

import (
	"strings"
	"testing"
)

func autoSpec(filters ...any) searchSpec {
	return parseSpec(map[string]any{"filters": filters}, defaultSettings())
}

func fm(kv ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func TestAutoSelectKeptWithoutOptions(t *testing.T) {
	spec := autoSpec(fm("key", "f1", "attr", "brand", "options", "auto"), fm("key", "f2", "attr", "series"))
	if len(spec.Filters) != 1 || !spec.Filters[0].Auto || spec.Filters[0].Key != "f1" {
		t.Fatalf("filters = %+v", spec.Filters)
	}
}

func TestAutoRefusedOnPriceAreaBool(t *testing.T) {
	spec := autoSpec(fm("key", "min", "options", "auto"), fm("key", "area", "options", "auto"),
		fm("key", "f1", "attr", "pool", "kind", "bool", "options", "auto"))
	for _, f := range spec.Filters {
		if f.Auto {
			t.Errorf("%s is auto", f.Key)
		}
	}
}

func TestDependsOnRules(t *testing.T) {
	parent := fm("key", "f1", "attr", "brand", "options", "auto")
	cases := []struct {
		name    string
		filters []any
		want    string
	}{
		{"valid", []any{parent, fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f1")}, "f1"},
		{"self", []any{fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f2")}, ""},
		{"unknown", []any{parent, fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f5")}, ""},
		{"area", []any{fm("key", "area"), fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "area")}, ""},
		{"min", []any{fm("key", "min"), fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "min")}, ""},
		{"static child", []any{parent, fm("key", "f2", "attr", "series", "options", []any{"a"}, "depends_on", "f1")}, ""},
		{"chained", []any{parent, fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f1"),
			fm("key", "f3", "attr", "trim", "options", "auto", "depends_on", "f2")}, ""},
	}
	for _, c := range cases {
		spec := autoSpec(c.filters...)
		got := ""
		for _, f := range spec.Filters {
			if f.Key == c.filters[len(c.filters)-1].(map[string]any)["key"] {
				got = f.DependsOn
			}
		}
		if got != c.want {
			t.Errorf("%s: DependsOn = %q, want %q", c.name, got, c.want)
		}
		if len(spec.Filters) != len(c.filters) {
			t.Errorf("%s: %d filters kept of %d", c.name, len(spec.Filters), len(c.filters))
		}
	}
}

func TestReadQueryDependentAndAuto(t *testing.T) {
	spec := autoSpec(fm("key", "f1", "attr", "brand", "options", "auto"),
		fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f1"),
		fm("key", "f3", "attr", "size.value", "kind", "max", "options", "auto"))
	q := readQuery(map[string]string{"f2": "Series B"}, spec, nil)
	if q.Vals["f2"] != "Series B" {
		t.Errorf("child dropped without parent: %v", q.Vals)
	}
	q = readQuery(map[string]string{"f1": "Brand A", "f2": "Series B", "f3": "12.5"}, spec, nil)
	if q.Vals["f1"] != "Brand A" || q.Vals["f2"] != "Series B" || q.Vals["f3"] != "12.5" {
		t.Errorf("vals = %v", q.Vals)
	}
	q = readQuery(map[string]string{"f1": "a\x01b", "f2": strings.Repeat("x", 101), "f3": "-1"}, spec, nil)
	if len(q.Vals) != 0 {
		t.Errorf("vals = %v", q.Vals)
	}
	if q = readQuery(map[string]string{"f1": strings.Repeat("x", 100)}, spec, nil); len(q.Vals) != 1 {
		t.Errorf("100 runes refused: %v", q.Vals)
	}
}

func TestAutoOptionProps(t *testing.T) {
	f := autoSpec(fm("key", "f1", "attr", "size", "kind", "max", "options", "auto", "step", "0", "thousands", ",", "pending", "Pick first", "option_text", "{v} units")).Filters[0]
	if f.Step != "" || f.Thousands != "," || f.Pending != "Pick first" || f.OptionText != "{v} units" {
		t.Errorf("filter = %+v", f)
	}
	if f = autoSpec(fm("key", "f1", "attr", "size", "kind", "max", "options", "auto", "step", "x", "thousands", "5")).Filters[0]; f.Step != "" || f.Thousands != "" {
		t.Errorf("filter = %+v", f)
	}
	if f = autoSpec(fm("key", "f1", "attr", "size", "kind", "max", "options", "auto", "step", "500")).Filters[0]; f.Step != "500" {
		t.Errorf("step = %q", f.Step)
	}
}
