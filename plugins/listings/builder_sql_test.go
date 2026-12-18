package main

import (
	"strings"
	"testing"
)

func sqlFor(t *testing.T, name string, p sourceParams) (string, []any) {
	t.Helper()
	sql, args, ok := sourceSQL(name, p, defaultSettings())
	if !ok {
		t.Fatalf("%s: not ok", name)
	}
	return sql, args
}

func TestSourceSQLBase(t *testing.T) {
	for _, name := range []string{"latest", "featured", "similar", "by_contact", "by_area", "by_ref", "archived"} {
		sql, args := sqlFor(t, name, sourceParams{Limit: 6, Entry: "e1"})
		for _, want := range []string{"schema_slug IN (SELECT jsonb_array_elements_text(", "published", "@> to_jsonb(status)", "LIMIT $"} {
			if !strings.Contains(sql, want) {
				t.Errorf("%s: missing %q in %s", name, want, sql)
			}
		}
		hidden, archived := `["withdrawn"]`, `["sold","let"]`
		var gotHidden, gotArchived bool
		for _, a := range args {
			gotHidden = gotHidden || a == hidden
			gotArchived = gotArchived || a == archived
		}
		if !gotHidden || !gotArchived {
			t.Errorf("%s: args %v lack the hidden and archived lists", name, args)
		}
		neg := strings.Count(sql, "NOT (")
		wantNeg := 2
		if name == "archived" {
			wantNeg = 1
		}
		if neg != wantNeg {
			t.Errorf("%s: %d negated status conditions, want %d", name, neg, wantNeg)
		}
		if name == "archived" && !strings.Contains(sql, "COALESCE(x.status_changed_at, x.listed_at) DESC") {
			t.Errorf("archived order: %s", sql)
		}
	}
}

func TestSourceSQLPerSource(t *testing.T) {
	sql, _ := sqlFor(t, "featured", sourceParams{Limit: 6})
	if !strings.Contains(sql, "AND featured") {
		t.Errorf("featured: %s", sql)
	}
	sql, args := sqlFor(t, "by_contact", sourceParams{Limit: 6, Entry: "c9"})
	if !strings.Contains(sql, "contact_id = $") || !hasArg(args, "c9") {
		t.Errorf("by_contact: %s %v", sql, args)
	}
	sql, args = sqlFor(t, "by_area", sourceParams{Limit: 6, Entry: "a1"})
	if !strings.Contains(sql, "area_id = $") || !hasArg(args, "a1") {
		t.Errorf("by_area: %s %v", sql, args)
	}
	sql, args = sqlFor(t, "latest", sourceParams{Limit: 6, Market: "rent", FilterAttr: "bedrooms", FilterValue: "3"})
	if !strings.Contains(sql, "x.market = $") || !strings.Contains(sql, "x.facets ->> $") ||
		!hasArg(args, "rent") || !hasArg(args, "bedrooms") || !hasArg(args, "3") {
		t.Errorf("filters: %s %v", sql, args)
	}
	_, args = sqlFor(t, "latest", sourceParams{Limit: 6, FilterAttr: "bedrooms"})
	if hasArg(args, "bedrooms") {
		t.Errorf("filter_attr without a value must not filter: %v", args)
	}
}

func TestSourceSQLSimilar(t *testing.T) {
	sql, args := sqlFor(t, "similar", sourceParams{Limit: 4, Entry: "e1", TypeAttr: "property_type"})
	for _, want := range []string{"<> c.entity_id", "c.price_minor * 0.8", "c.price_minor * 1.2", "price_minor IS NOT NULL",
		"x.market IS NOT DISTINCT FROM c.market", "x.facets ->> $", "(x.area_id IS NOT DISTINCT FROM c.area_id) DESC"} {
		if !strings.Contains(sql, want) {
			t.Errorf("similar: missing %q in %s", want, sql)
		}
	}
	if !hasArg(args, "e1") || !hasArg(args, "property_type") {
		t.Errorf("args = %v", args)
	}
	sql, _ = sqlFor(t, "similar", sourceParams{Limit: 4, Entry: "e1"})
	if strings.Contains(sql, "x.facets ->> $") {
		t.Errorf("no type_attr must not match types: %s", sql)
	}
}

func TestSourceSQLNotOK(t *testing.T) {
	for _, name := range []string{"by_contact", "by_area", "by_ref", "similar", "nope", ""} {
		if _, _, ok := sourceSQL(name, sourceParams{Limit: 6}, defaultSettings()); ok {
			t.Errorf("%q without an entry must not be ok", name)
		}
	}
}

func TestSourceSQLNoParamText(t *testing.T) {
	p := sourceParams{Limit: 6, Market: "MARKETX", FilterAttr: "attrx", FilterValue: "VALUEX", Entry: "ENTRYX", TypeAttr: "typex"}
	for _, name := range []string{"latest", "similar", "by_area", "by_ref", "archived"} {
		sql, _ := sqlFor(t, name, p)
		for _, bad := range []string{"MARKETX", "attrx", "VALUEX", "ENTRYX", "typex", "withdrawn", "listing"} {
			if strings.Contains(sql, bad) {
				t.Errorf("%s: %q in the SQL text", name, bad)
			}
		}
	}
}

func hasArg(args []any, v any) bool {
	for _, a := range args {
		if a == v {
			return true
		}
	}
	return false
}

func TestReadParams(t *testing.T) {
	cases := []struct {
		name  string
		p     map[string]any
		req   int
		limit int
	}{
		{"default", nil, 0, 6},
		{"param number", map[string]any{"limit": float64(12)}, 0, 12},
		{"param text", map[string]any{"limit": "12"}, 0, 12},
		{"request limit", nil, 9, 9},
		{"param wins", map[string]any{"limit": float64(3)}, 9, 3},
		{"zero", map[string]any{"limit": float64(0)}, 0, 6},
		{"too big", map[string]any{"limit": float64(49)}, 0, 6},
		{"text junk", map[string]any{"limit": "x"}, 0, 6},
		{"request too big", nil, 49, 6},
		{"max", map[string]any{"limit": float64(48)}, 0, 48},
	}
	for _, c := range cases {
		if got := readParams(c.p, c.req, "").Limit; got != c.limit {
			t.Errorf("%s: limit = %d, want %d", c.name, got, c.limit)
		}
	}
	p := readParams(map[string]any{"filter_attr": "Bad Attr!", "type_attr": "property_type", "market": " sale ", "filter_value": float64(3)}, 0, "")
	if p.FilterAttr != "" || p.TypeAttr != "property_type" || p.Market != "sale" || p.FilterValue != "3" {
		t.Errorf("params = %+v", p)
	}
	if got := readParams(nil, 0, "e7").Entry; got != "e7" {
		t.Errorf("entity id fallback = %q", got)
	}
	if got := readParams(map[string]any{"entry": "e1"}, 0, "e7").Entry; got != "e1" {
		t.Errorf("entry param = %q", got)
	}
	if got := readParams(map[string]any{"entry": "a b;"}, 0, "e7").Entry; got != "" {
		t.Errorf("bad entry = %q", got)
	}
	if got := readParams(nil, 0, "bad id!").Entry; got != "" {
		t.Errorf("bad entity id = %q", got)
	}
}

func TestSourceSQLByRef(t *testing.T) {
	sql, args := sqlFor(t, "by_ref", sourceParams{Limit: 6, Entry: "c1", Descendants: true})
	if !strings.Contains(sql, "(x.refs @> ARRAY[$") || !strings.Contains(sql, "OR x.ancestors @> ARRAY[$") || !hasArg(args, "c1") {
		t.Errorf("descendants: %s %v", sql, args)
	}
	sql, _ = sqlFor(t, "by_ref", sourceParams{Limit: 6, Entry: "c1"})
	if strings.Contains(sql, "ancestors") || !strings.Contains(sql, "x.refs @> ARRAY[$") {
		t.Errorf("no descendants: %s", sql)
	}
	for _, attr := range []string{"categories", "area", ""} {
		if _, _, ok := sourceSQL("by_ref", sourceParams{Limit: 6, Entry: "c1", Attr: attr}, defaultSettings()); !ok {
			t.Errorf("attr %q must be ok", attr)
		}
	}
	if _, _, ok := sourceSQL("by_ref", sourceParams{Limit: 6, Entry: "c1", Attr: "price"}, defaultSettings()); ok {
		t.Error("an attr that is no reference attribute must not be ok")
	}
	// placed_first changes nothing: there is no placement source yet.
	a, _ := sqlFor(t, "by_ref", sourceParams{Limit: 6, Entry: "c1", PlacedFirst: true})
	b, _ := sqlFor(t, "by_ref", sourceParams{Limit: 6, Entry: "c1"})
	if a != b {
		t.Error("placed_first changed the statement")
	}
}

func TestReadParamsByRef(t *testing.T) {
	p := readParams(map[string]any{"attr": "area", "descendants": "0", "placed_first": false, "entry": "c1"}, 0, "")
	if p.Attr != "area" || p.Descendants || p.PlacedFirst || p.Entry != "c1" {
		t.Errorf("params = %+v", p)
	}
	p = readParams(nil, 0, "page1")
	if !p.Descendants || !p.PlacedFirst || p.Attr != "" || p.Entry != "page1" {
		t.Errorf("defaults = %+v", p)
	}
	if p = readParams(map[string]any{"attr": "bad attr!", "descendants": "maybe"}, 0, ""); p.Attr != "" || !p.Descendants {
		t.Errorf("bad values = %+v", p)
	}
}

func TestSourceSQLReturnsCardAndFeatured(t *testing.T) {
	sql, _ := sqlFor(t, "latest", sourceParams{Limit: 6})
	for _, want := range []string{"'card', y.ld -> 'card'", "'featured', y.featured"} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q in %s", want, sql)
		}
	}
}
