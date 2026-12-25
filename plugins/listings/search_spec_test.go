package main

import (
	"slices"
	"strings"
	"testing"
)

// searchProps is the neutral fixture of the section props.
func searchProps() map[string]any {
	return map[string]any{
		"filters": []any{
			map[string]any{"key": "f1", "attr": "size", "kind": "range", "label": "Size", "options": []any{
				map[string]any{"value": 1.0, "label": "1+"}, map[string]any{"value": 2.0, "label": "2+"}}},
			map[string]any{"key": "type", "attr": "kind", "kind": "select", "options": []any{
				map[string]any{"value": "semi", "label": "Semi"}}},
			map[string]any{"key": "min", "attr": "ignored"},
			map[string]any{"key": "max"},
			map[string]any{"key": "f2", "attr": "garden", "kind": "bool"},
			map[string]any{"key": "f3", "attr": "area_m2", "kind": "range"},
			map[string]any{"key": "area"},
		},
		"sort": map[string]any{"options": []any{"newest", "price_asc", "bogus"}, "default": "price_asc"},
	}
}

func TestParseSpec(t *testing.T) {
	s := parseSpec(searchProps(), defaultSettings())
	var keys []string
	for _, f := range s.Filters {
		keys = append(keys, f.Key)
	}
	if !slices.Equal(keys, []string{"f1", "type", "min", "max", "f2", "f3", "area"}) {
		t.Fatalf("filters = %v", keys)
	}
	if s.Filters[0].Options[1].Text != "2" || s.Filters[0].Options[1].Value != 2.0 || s.Filters[1].Options[0].Label != "Semi" {
		t.Errorf("options = %+v %+v", s.Filters[0].Options, s.Filters[1].Options)
	}
	if s.Filters[2].Attr != "" || s.Filters[2].Kind != "range" || s.Filters[6].Schema != "area" {
		t.Errorf("min/area = %+v %+v", s.Filters[2], s.Filters[6])
	}
	if !slices.Equal(s.Sorts, []string{"newest", "price_asc"}) || s.Sort != "price_asc" {
		t.Errorf("sorts %v default %q", s.Sorts, s.Sort)
	}
	if s.PerPage != 12 || s.Text["count"] != "{n} entries" || s.Text["enquire"] != "" {
		t.Errorf("per page %d text %v", s.PerPage, s.Text)
	}
}

func TestParseSpecDropsBadInput(t *testing.T) {
	f := func(m map[string]any) []any { return []any{m} }
	for name, c := range map[string]map[string]any{
		"bad attr name":    {"filters": f(map[string]any{"key": "f1", "attr": "Bad-Name", "kind": "bool"})},
		"injected attr":    {"filters": f(map[string]any{"key": "f1", "attr": "a;drop", "kind": "bool"})},
		"unknown key":      {"filters": f(map[string]any{"key": "f7", "attr": "size", "kind": "bool"})},
		"select no opts":   {"filters": f(map[string]any{"key": "f1", "attr": "size"})},
		"not an object":    {"filters": []any{"f1", 3.0, nil}},
		"filters not list": {"filters": "f1"},
	} {
		if got := parseSpec(c, defaultSettings()); len(got.Filters) != 0 {
			t.Errorf("%s: kept %+v", name, got.Filters)
		}
	}
	dup := parseSpec(map[string]any{"filters": []any{
		map[string]any{"key": "min", "label": "First"}, map[string]any{"key": "min", "label": "Second"}}}, defaultSettings())
	if len(dup.Filters) != 1 || dup.Filters[0].Label != "First" {
		t.Errorf("duplicate keys: %+v", dup.Filters)
	}
	var many []any
	for _, k := range []string{"f1", "f2", "f3", "f4", "f5", "f6", "type", "area", "min", "max", "f1"} {
		many = append(many, map[string]any{"key": k, "attr": "a", "options": []any{"x"}})
	}
	if got := parseSpec(map[string]any{"filters": many}, defaultSettings()); len(got.Filters) != maxSearchFilters {
		t.Errorf("%d filters kept", len(got.Filters))
	}
	// Per page, sort, fixed, labels, similar path.
	for in, want := range map[any]int{0.0: 12, 49.0: 12, "12": 12, 24.0: 24, 12.5: 12, nil: 12} {
		got := parseSpec(map[string]any{"per_page": in}, defaultSettings())
		if got.PerPage != want {
			t.Errorf("per_page %v = %d, want %d", in, got.PerPage, want)
		}
	}
	s := parseSpec(map[string]any{
		"sort":         map[string]any{"options": []any{"nope"}, "default": "nope"},
		"fixed":        map[string]any{"market": "sale", "Bad": "x", "size": []any{1.0, "two", map[string]any{}}, "empty": []any{}},
		"labels":       map[string]any{"under_offer": map[string]any{"tone": "warning"}, "sold": map[string]any{"label": "Gone", "tone": "loud"}, "x": 3.0},
		"similar_path": "/entries?x=1",
	}, defaultSettings())
	if len(s.Sorts) != 4 || s.Sort != "newest" {
		t.Errorf("sorts %v / %q", s.Sorts, s.Sort)
	}
	if len(s.Fixed) != 2 || !slices.Equal(s.Fixed["market"], []any{"sale"}) || len(s.Fixed["size"]) != 2 {
		t.Errorf("fixed = %v", s.Fixed)
	}
	if s.Labels["under_offer"] != (statusLabel{"Under offer", "warning"}) || s.Labels["sold"] != (statusLabel{"Gone", "neutral"}) || len(s.Labels) != 2 {
		t.Errorf("labels = %v", s.Labels)
	}
	if s.SimilarPath != "" {
		t.Errorf("similar path = %q", s.SimilarPath)
	}
}

func TestReadQuery(t *testing.T) {
	spec := parseSpec(searchProps(), defaultSettings())
	ids := map[string]bool{"a1": true}
	cases := []struct {
		name string
		q    map[string]string
		key  string
		want string
	}{
		{"min ok", map[string]string{"min": "200000"}, "min", "200000"},
		{"min letters", map[string]string{"min": "abc"}, "min", ""},
		{"min negative", map[string]string{"min": "-1"}, "min", ""},
		{"min exponent", map[string]string{"min": "1e3"}, "min", ""},
		{"min decimal", map[string]string{"min": "200000.5"}, "min", ""},
		{"max too long", map[string]string{"max": "1000000000000"}, "max", ""},
		{"select ok", map[string]string{"type": "semi"}, "type", "semi"},
		{"select unknown", map[string]string{"type": "flat"}, "type", ""},
		{"range option ok", map[string]string{"f1": "2"}, "f1", "2"},
		{"range option unknown", map[string]string{"f1": "3"}, "f1", ""},
		{"bool 1", map[string]string{"f2": "1"}, "f2", "1"},
		{"bool true", map[string]string{"f2": "true"}, "f2", ""},
		{"free range ok", map[string]string{"f3": "12.5"}, "f3", "12.5"},
		{"free range bad", map[string]string{"f3": "NaN"}, "f3", ""},
		{"undeclared key", map[string]string{"f7": "1", "f4": "1"}, "f4", ""},
		{"area listed", map[string]string{"area": "a1"}, "area", "a1"},
		{"area unlisted", map[string]string{"area": "zz"}, "area", ""},
	}
	for _, c := range cases {
		if got := readQuery(c.q, spec, ids).Vals[c.key]; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if q := readQuery(map[string]string{"f7": "1"}, spec, ids); len(q.Vals) != 0 {
		t.Errorf("undeclared key kept: %v", q.Vals)
	}
	for in, want := range map[string]int{"0": 1, "1001": 1, "x": 1, "": 1, "2": 2, "1000": 1000} {
		if got := readQuery(map[string]string{"page": in}, spec, ids).Page; got != want {
			t.Errorf("page %q = %d, want %d", in, got, want)
		}
	}
	if q := readQuery(map[string]string{"sort": "bogus"}, spec, ids); q.Sort != "price_asc" {
		t.Errorf("unknown sort = %q", q.Sort)
	}
	if q := readQuery(map[string]string{"sort": "newest", "view": "list"}, spec, ids); q.Sort != "newest" || q.View != "list" {
		t.Errorf("sort/view = %q %q", q.Sort, q.View)
	}
	if q := readQuery(map[string]string{"sort": "oldest", "view": "table"}, spec, ids); q.Sort != "price_asc" || q.View != "grid" {
		t.Errorf("not allowed sort/view = %q %q", q.Sort, q.View)
	}
	if q := readQuery(map[string]string{"q": " Orchard "}, spec, ids); q.Q != "Orchard" {
		t.Errorf("q = %q", q.Q)
	}
	if q := readQuery(map[string]string{"q": strings.Repeat("a", 101)}, spec, ids); q.Q != "" {
		t.Error("101 rune q kept")
	}
	if q := readQuery(map[string]string{"q": strings.Repeat("a", 100)}, spec, ids); q.Q == "" {
		t.Error("100 rune q dropped")
	}
}

func TestHumanise(t *testing.T) {
	for in, want := range map[string]string{"under_offer": "Under offer", "sold": "Sold", "": "", "a-b__c": "A b c", "été": "Été"} {
		if got := humanise(in); got != want {
			t.Errorf("humanise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOptionsMustFitFilterKind(t *testing.T) {
	opt := func(v any) map[string]any { return map[string]any{"value": v, "label": "x"} }
	spec := parseSpec(map[string]any{"filters": []any{
		map[string]any{"key": "f1", "attr": "size", "kind": "range", "options": []any{opt("2+"), opt(3.0)}},
		map[string]any{"key": "max", "options": []any{opt("250k"), opt(250000.5), opt(300000.0)}},
	}}, defaultSettings())
	if len(spec.Filters) != 2 || len(spec.Filters[0].Options) != 1 || len(spec.Filters[1].Options) != 1 {
		t.Fatalf("options kept: %+v", spec.Filters)
	}
	for key, v := range map[string]string{"f1": "2+", "max": "250k"} {
		if got := readQuery(map[string]string{key: v}, spec, nil).Vals[key]; got != "" {
			t.Errorf("%s=%q accepted", key, v)
		}
	}
	// Even a hand-built option list cannot let a malformed value through.
	f := filterSpec{Key: "f1", Kind: "range", Options: []option{{Text: "2+", Value: "2+"}}}
	if acceptValue(f, "2+", nil) {
		t.Error("range value 2+ accepted")
	}
}

func TestParseQAttrs(t *testing.T) {
	for name, c := range map[string]struct {
		in   any
		want []string
	}{
		"absent": {nil, nil},
		"mixed":  {[]any{"style", "series", "style", "bad name", "a.b.c.d", 1.0}, []string{"style", "series"}},
		"dotted": {[]any{"dim.width"}, []string{"dim.width"}},
		"cap":    {[]any{"a", "b", "c", "d", "e", "f", "g", "h", "i"}, []string{"a", "b", "c", "d", "e", "f", "g", "h"}},
	} {
		if got := parseQAttrs(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
