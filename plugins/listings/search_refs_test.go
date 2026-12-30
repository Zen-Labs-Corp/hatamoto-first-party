package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func refSpec(t *testing.T, filter map[string]any, extra map[string]any) searchSpec {
	t.Helper()
	props := map[string]any{"filters": []any{filter}}
	for k, v := range extra {
		props[k] = v
	}
	spec := parseSpec(props, defaultSettings())
	for i, f := range spec.Filters {
		if f.Kind == "ref_any" {
			spec.Filters[i].Options = []option{{Value: "c1", Text: "c1", Label: "Cafes"}, {Value: "c2", Text: "c2", Label: "Pubs"}, {Value: "c3", Text: "c3", Label: "Bars"}}
		}
	}
	return spec
}

func TestParseRefAny(t *testing.T) {
	spec := refSpec(t, map[string]any{"key": "f1", "kind": "ref_any", "schema": "category", "descendants": true, "label": "Category"}, nil)
	if len(spec.Filters) != 1 {
		t.Fatalf("filters = %+v", spec.Filters)
	}
	f := spec.Filters[0]
	if f.Kind != "ref_any" || f.Schema != "category" || !f.Descendants || f.Attr != "" || f.Auto {
		t.Errorf("filter = %+v", f)
	}
	if f := parseFilters([]any{map[string]any{"key": "f1", "kind": "ref_any"}})[0]; f.Schema != "category" || f.Descendants {
		t.Errorf("defaults = %+v", f)
	}
	if f := parseFilters([]any{map[string]any{"key": "f1", "kind": "ref_any", "schema": "Bad Slug!"}})[0]; f.Schema != "category" {
		t.Errorf("bad schema = %q", f.Schema)
	}
	if f := parseFilters([]any{map[string]any{"key": "f1", "kind": "ref_any", "attr": "x", "options": []any{"a"}}})[0]; len(f.Options) != 0 {
		t.Errorf("static options kept: %+v", f.Options)
	}
}

func TestParseAttrlessKinds(t *testing.T) {
	got := parseFilters([]any{
		map[string]any{"key": "f1", "kind": "claimed", "label": "Claimed"},
		map[string]any{"key": "f2", "kind": "rating_min", "options": []any{3.0, 4.0, "x"}},
		map[string]any{"key": "f3", "kind": "rating_min"}, // no options: dropped
	})
	if len(got) != 2 || got[0].Kind != "claimed" || got[1].Kind != "rating_min" || len(got[1].Options) != 2 {
		t.Fatalf("filters = %+v", got)
	}
}

func TestAcceptRefs(t *testing.T) {
	spec := refSpec(t, map[string]any{"key": "f1", "kind": "ref_any"}, nil)
	f := spec.Filters[0]
	many := make([]string, 21)
	for i := range many {
		many[i] = "c1"
	}
	for v, want := range map[string]bool{
		"c1": true, "c1,c3": true, "c1,c2,c3": true,
		"c9": false, "c1,c9": false, "c1,c1": false, "c1,": false, ",c1": false, "": false,
		strings.Join(many, ","): false,
	} {
		if got := acceptValue(f, v, nil); got != want {
			t.Errorf("accept %q = %v, want %v", v, got, want)
		}
	}
}

func TestAcceptRefsCapsAtTwenty(t *testing.T) {
	f := filterSpec{Key: "f1", Kind: "ref_any"}
	var ids []string
	for i := 0; i < 21; i++ {
		id := fmt.Sprintf("c%d", i)
		f.Options = append(f.Options, option{Text: id})
		ids = append(ids, id)
	}
	if !acceptValue(f, strings.Join(ids[:20], ","), nil) || acceptValue(f, strings.Join(ids, ","), nil) {
		t.Error("the cap is 20 ids")
	}
}

func TestParseQFields(t *testing.T) {
	for name, c := range map[string]struct {
		in   any
		want []string
	}{
		"absent":    {nil, []string{"address"}},
		"all":       {[]any{"address", "name", "text"}, []string{"address", "name", "text"}},
		"order":     {[]any{"text", "name"}, []string{"text", "name"}},
		"junk":      {[]any{"x", 3.0, "name", "name"}, []string{"name"}},
		"only junk": {[]any{"x"}, []string{"address"}},
		"string":    {"name", []string{"address"}},
	} {
		if got := parseQFields(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func refWhere(spec searchSpec, vals map[string]string) (string, []any) {
	s := defaultSettings()
	q := readQuery(vals, spec, map[string]bool{"a1": true})
	return alertWhere(spec, q, s)
}

func TestRefAnySQL(t *testing.T) {
	spec := refSpec(t, map[string]any{"key": "f1", "kind": "ref_any"}, nil)
	w, args := refWhere(spec, map[string]string{"f1": "c1,c3"})
	if !strings.HasSuffix(w, " AND refs && $3::text[]") || strings.Contains(w, "ancestors") {
		t.Errorf("where = %s", w)
	}
	if !slices.Contains(args, any("{c1,c3}")) {
		t.Errorf("args = %v", args)
	}
	spec = refSpec(t, map[string]any{"key": "f1", "kind": "ref_any", "descendants": true}, nil)
	w, args = refWhere(spec, map[string]string{"f1": "c2"})
	if !strings.HasSuffix(w, "AND (refs && $3::text[] OR ancestors && $3::text[])") || !slices.Contains(args, any("{c2}")) || len(args) != 3 {
		t.Errorf("where = %s args = %v", w, args)
	}
	assertGuardWords(t, w)
}

func TestFilterCondRefAnyRechecksIDs(t *testing.T) {
	f := filterSpec{Key: "f1", Kind: "ref_any"}
	for _, v := range []string{"a'b", "a,b}", "a,,b", "", "a b"} {
		if _, ok := filterCond(f, v); ok {
			t.Errorf("accepted %q", v)
		}
	}
	if _, ok := filterCond(f, "a,b"); !ok {
		t.Error("rejected a,b")
	}
}

func TestAreaDescendantsSQL(t *testing.T) {
	s := defaultSettings()
	plain := parseSpec(map[string]any{"filters": []any{map[string]any{"key": "area"}}}, s)
	w, _ := refWhere(plain, map[string]string{"area": "a1"})
	if !strings.HasSuffix(w, " AND area_id = $3::text") {
		t.Errorf("plain: %s", w)
	}
	desc := parseSpec(map[string]any{"filters": []any{map[string]any{"key": "area", "descendants": true}}}, s)
	w, args := refWhere(desc, map[string]string{"area": "a1"})
	if !strings.HasSuffix(w, " AND (area_id = $3::text OR ancestors @> ARRAY[$3::text])") || len(args) != 3 {
		t.Errorf("descendants: %s %v", w, args)
	}
}

func TestQFieldsSQL(t *testing.T) {
	s := defaultSettings()
	q := map[string]string{"q": "tea"}
	where := func(props map[string]any) string {
		spec := parseSpec(props, s)
		w, _ := alertWhere(spec, readQuery(q, spec, nil), s)
		return w
	}
	def := where(map[string]any{})
	want := `ILIKE $3::text ESCAPE '\')`
	// Default: the three address facets only, as before the section had q_fields.
	const wantAll = `published AND NOT ($1::jsonb @> to_jsonb(status)) AND NOT ($2::jsonb @> to_jsonb(status)) AND (COALESCE(facets ->> $4::text, '') ILIKE $3::text ESCAPE '\' OR COALESCE(facets ->> $5::text, '') ILIKE $3::text ESCAPE '\' OR COALESCE(facets ->> $6::text, '') ILIKE $3::text ESCAPE '\')`
	if def != wantAll || !strings.HasSuffix(def, want) {
		t.Errorf("default: %s", def)
	}
	if got := where(map[string]any{"q_fields": []any{"address"}}); got != def {
		t.Errorf("explicit address differs:\n%s\n%s", got, def)
	}
	w := where(map[string]any{"q_fields": []any{"name", "text"}})
	if !strings.Contains(w, "(name ILIKE $3::text ESCAPE '\\' OR search_text ILIKE $3::text ESCAPE '\\')") || strings.Contains(w, "facets ->>") {
		t.Errorf("name,text: %s", w)
	}
	w = where(map[string]any{"q_fields": []any{"address", "name", "text"}})
	if strings.Count(w, "ILIKE") != 5 {
		t.Errorf("all: %s", w)
	}
}

func TestRefAnyView(t *testing.T) {
	spec := refSpec(t, map[string]any{"key": "f1", "kind": "ref_any", "label": "Category"}, nil)
	q := readQuery(map[string]string{"f1": "c1,c3"}, spec, nil)
	if q.Vals["f1"] != "c1,c3" {
		t.Fatalf("vals = %v", q.Vals)
	}
	v := filterViews(spec, q, nil)[0]
	opts := v["options"].([]map[string]any)
	if v["kind_select"] != true || v["kind_bool"] != false || v["kind_number"] != false || len(opts) != 4 {
		t.Fatalf("view = %v", v)
	}
	if last := opts[3]; last["v"] != "c1,c3" || last["l"] != "Cafes, Bars" || last["sel"] != true {
		t.Errorf("extra option = %v", last)
	}
	q = readQuery(map[string]string{"f1": "c2"}, spec, nil)
	if got := filterViews(spec, q, nil)[0]["options"].([]map[string]any); len(got) != 3 || got[1]["sel"] != true {
		t.Errorf("single = %v", got)
	}
}

func TestClaimedView(t *testing.T) {
	spec := parseSpec(map[string]any{"filters": []any{map[string]any{"key": "f1", "kind": "claimed", "label": "Claimed"}}}, defaultSettings())
	q := readQuery(map[string]string{"f1": "1"}, spec, nil)
	v := filterViews(spec, q, nil)[0]
	if v["kind_bool"] != true || v["kind_select"] != false || v["kind_number"] != false || v["checked"] != true {
		t.Errorf("view = %v", v)
	}
	if q := readQuery(map[string]string{"f1": "2"}, spec, nil); len(q.Vals) != 0 {
		t.Errorf("vals = %v", q.Vals)
	}
}

func TestAlertKeepsDirectoryFilters(t *testing.T) {
	s := defaultSettings()
	spec := refSpec(t, map[string]any{"key": "f1", "kind": "ref_any", "descendants": true, "label": "Category"}, map[string]any{"q_fields": []any{"name", "text"}})
	q := readQuery(map[string]string{"f1": "c1,c2", "q": "tea"}, spec, nil)
	a := snapshot("/dir", spec, q, nil, s)
	if !a.Filters[0].Desc || !slices.Equal(a.QFields, []string{"name", "text"}) || a.Filters[0].Value != nil {
		t.Fatalf("snapshot = %+v", a)
	}
	if a.Title != "Cafes, Pubs, matching your search words" {
		t.Errorf("title = %q", a.Title)
	}
	rs, rq := a.spec()
	want, wargs := alertWhere(spec, q, s)
	got, gargs := alertWhere(rs, rq, s)
	if got != want || !slices.Equal(gargs, wargs) {
		t.Errorf("replay differs:\n%s %v\n%s %v", got, gargs, want, wargs)
	}
}

func TestRatingAndClaimedSQL(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(map[string]any{"filters": []any{
		map[string]any{"key": "f1", "kind": "rating_min", "options": []any{3.0, 4.0, 4.5}},
		map[string]any{"key": "f2", "kind": "claimed"},
	}}, s)
	q := readQuery(map[string]string{"f1": "4", "f2": "1"}, spec, nil)
	w, args := alertWhere(spec, q, s)
	if !strings.HasSuffix(w, " AND (rating_count > 0 AND rating_avg >= $3::text::numeric) AND claimed") || !slices.Contains(args, any("4")) {
		t.Errorf("where = %s args = %v", w, args)
	}
	if q := readQuery(map[string]string{"f1": "2", "f2": "0"}, spec, nil); len(q.Vals) != 0 {
		t.Errorf("vals = %v", q.Vals)
	}
	for _, id := range []string{"rating", "reviews"} {
		if b := buildSearch(spec, searchQuery{Sort: id}, s, false); b.Order != orders[id] || !strings.Contains(b.Order, "NULLS LAST") {
			t.Errorf("%s order = %q", id, b.Order)
		}
	}
	page, _ := buildSearch(spec, searchQuery{Sort: "rating"}, s, false).pageSQL(10, 0)
	if !strings.Contains(page, "ORDER BY x.rating_avg DESC NULLS LAST, x.rating_count DESC, x.entity_id") || !strings.Contains(page, "'rating_avg', x.rating_avg") {
		t.Errorf("page = %s", page)
	}
	assertGuardWords(t, page)
}
