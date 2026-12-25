package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// hostileProps is a spec whose attribute and option names are distinctive, so
// a test can look for them in the SQL text.
func hostileProps() map[string]any {
	return map[string]any{
		"filters": []any{
			map[string]any{"key": "f1", "attr": "size_zq", "kind": "range", "options": []any{1.0, 2.0}},
			map[string]any{"key": "f2", "attr": "style_zq", "options": []any{map[string]any{"value": "semi_zq", "label": "Semi"}}},
			map[string]any{"key": "f3", "attr": "garden_zq", "kind": "bool"},
			map[string]any{"key": "f4", "attr": "extent_zq", "kind": "range"},
			map[string]any{"key": "min"}, map[string]any{"key": "max"}, map[string]any{"key": "area"},
		},
		"fixed": map[string]any{"market": "sale_zq", "tier_zq": []any{"a_zq", "b_zq"}},
	}
}

func hostileQuery() map[string]string {
	return map[string]string{"q": `x'); DROP TABLE lst_entries;--`, "f1": "2", "f2": "semi_zq", "f3": "1", "f4": "12.5",
		"min": "200000", "max": "500000", "area": "area_zq", "sort": "price_desc"}
}

func TestSearchSQLBindsEverything(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(hostileProps(), s)
	q := readQuery(hostileQuery(), spec, map[string]bool{"area_zq": true})
	if len(q.Vals) != 7 || q.Q == "" {
		t.Fatalf("query = %+v", q)
	}
	b := buildSearch(spec, q, s, false)
	if len(b.User) != 8 {
		t.Fatalf("%d user conditions, want 8", len(b.User))
	}
	page, pargs := b.pageSQL(12, 24)
	widen, wargs := b.widenSQL()
	for name, st := range map[string]struct {
		sql  string
		args []any
	}{"page": {page, pargs}, "widen": {widen, wargs}} {
		assertGuardWords(t, st.sql)
		joined := fmt.Sprint(st.args...)
		for _, secret := range []string{"DROP TABLE", "x'", "size_zq", "style_zq", "garden_zq", "extent_zq", "semi_zq", "sale_zq", "tier_zq", "a_zq", "area_zq", "12.5", "200000", "500000"} {
			if strings.Contains(st.sql, secret) {
				t.Errorf("%s: SQL text holds the value %q", name, secret)
			}
			if !strings.Contains(fmt.Sprint(st.args), secret) && secret != "x'" && secret != "DROP TABLE" {
				if secret == "200000" || secret == "500000" {
					continue // sent in minor units
				}
				t.Errorf("%s: args lack %q: %s", name, secret, joined)
			}
		}
		if !strings.Contains(fmt.Sprint(st.args), "%DROP%") || !strings.Contains(fmt.Sprint(st.args), "%TABLE%") {
			t.Errorf("%s: q text is not bound", name)
		}
		for i := range st.args {
			if !strings.Contains(st.sql, "$"+fmt.Sprint(i+1)+"::") {
				t.Errorf("%s: placeholder $%d unused or untyped", name, i+1)
			}
		}
	}
	if !strings.Contains(fmt.Sprint(pargs), "20000000") || !strings.Contains(fmt.Sprint(pargs), "50000000") {
		t.Errorf("price bounds are not in minor units: %v", pargs)
	}
	for i := range b.User {
		if !strings.Contains(widen, "'h"+fmt.Sprint(i)+"'") {
			t.Errorf("widen has no h%d", i)
		}
	}
	if got := strings.Count(widen, "'h"); got != len(b.User) {
		t.Errorf("widen has %d keys, want %d", got, len(b.User))
	}
}

func TestSearchSQLOrderIsFixed(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(nil, s)
	for _, id := range []string{"newest", "oldest", "price_asc", "price_desc"} {
		if b := buildSearch(spec, searchQuery{Sort: id}, s, false); b.Order != orders[id] {
			t.Errorf("%s: %q", id, b.Order)
		}
	}
	for _, bad := range []string{"", "x; DROP", "listed_at"} {
		if b := buildSearch(spec, searchQuery{Sort: bad}, s, false); b.Order != orders["newest"] {
			t.Errorf("sort %q gave %q", bad, b.Order)
		}
	}
	if b := buildSearch(spec, searchQuery{Sort: "newest"}, s, true); b.Order != archiveNewest {
		t.Errorf("archive order = %q", b.Order)
	}
	if b := buildSearch(spec, searchQuery{Sort: "oldest"}, s, true); b.Order != orders["oldest"] {
		t.Errorf("archive oldest = %q", b.Order)
	}
	if w, a := (buildSearch(spec, searchQuery{Sort: "newest"}, s, false)).widenSQL(); w != "" || a != nil {
		t.Error("widen statement without a visitor filter")
	}
}

func TestIsArchive(t *testing.T) {
	s := defaultSettings()
	for name, c := range map[string]struct {
		fixed map[string]any
		want  bool
	}{
		"sold":         {map[string]any{"status": "sold"}, true},
		"sold and let": {map[string]any{"status": []any{"sold", "let"}}, true},
		"mixed":        {map[string]any{"status": []any{"sold", "available"}}, false},
		"none":         {map[string]any{"market": "sale"}, false},
		"available":    {map[string]any{"status": "available"}, false},
	} {
		if got := isArchive(parseSpec(map[string]any{"fixed": c.fixed}, s), s); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestQAttrsSQL(t *testing.T) {
	s := defaultSettings()
	where := func(props map[string]any) (string, []any) {
		spec := parseSpec(props, s)
		return alertWhere(spec, readQuery(map[string]string{"q": "tall"}, spec, nil), s)
	}
	def, _ := where(map[string]any{})
	w, args := where(map[string]any{"q_attrs": []any{"style", "dim.width"}})
	if strings.Count(w, "ILIKE") != strings.Count(def, "ILIKE")+2 {
		t.Errorf("one ILIKE per attr expected: %s", w)
	}
	if strings.Contains(w, "style") || strings.Contains(w, "width") {
		t.Errorf("attr names must be bound: %s", w)
	}
	var sawStyle, sawPath bool
	for _, a := range args {
		sawStyle = sawStyle || a == "style"
		sawPath = sawPath || a == "{dim,width}"
	}
	if !sawStyle || !sawPath {
		t.Errorf("args = %v", args)
	}
	if again, _ := where(map[string]any{"q_attrs": []any{}}); again != def {
		t.Errorf("no q_attrs must keep the SQL:\n%s\n%s", again, def)
	}
}

func TestQWordsAndSQL(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(map[string]any{"q_attrs": []any{"style"}}, s)
	where := func(q string) (string, []any) {
		return alertWhere(spec, readQuery(map[string]string{"q": q}, spec, nil), s)
	}
	one, oneArgs := where("tall")
	two, twoArgs := where("alpha beta")
	if strings.Count(two, " AND (COALESCE") != strings.Count(one, " AND (COALESCE")+1 {
		t.Errorf("one word must stay one group: %s", one)
	}
	if strings.Count(two, "ILIKE") != 2*strings.Count(one, "ILIKE") {
		t.Errorf("two words must double the ILIKEs: %s", two)
	}
	var pats []string
	for _, a := range twoArgs {
		if p, ok := a.(string); ok && strings.HasPrefix(p, "%") {
			pats = append(pats, p)
		}
	}
	if !slices.Equal(pats, []string{"%alpha%", "%beta%"}) {
		t.Errorf("patterns = %v", pats)
	}
	if slices.Contains(oneArgs, any("%tall%")) == false {
		t.Errorf("one word args = %v", oneArgs)
	}
	for q, want := range map[string]int{"a a A": 1, "a b c d e f g h": 6, "  ": 0} {
		if got := len(qWords(q)); got != want {
			t.Errorf("qWords(%q) = %d words, want %d", q, got, want)
		}
	}
	if qWords("  ") != nil {
		t.Error("blank q must give no words")
	}
	w, a := where("a b c d e f g h")
	n := 0
	for _, x := range a {
		if p, ok := x.(string); ok && strings.HasPrefix(p, "%") {
			n++
		}
	}
	if n != 6 || strings.Count(w, " AND (COALESCE") != strings.Count(one, " AND (COALESCE")+5 {
		t.Errorf("8 words: %d patterns, %s", n, w)
	}
}

func TestSearchSQLReturnsCardAndFeatured(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(map[string]any{}, s)
	page, _ := buildSearch(spec, readQuery(map[string]string{}, spec, nil), s, false).pageSQL(12, 0)
	for _, want := range []string{"'card', x.ld -> 'card'", "'featured', x.featured"} {
		if !strings.Contains(page, want) {
			t.Errorf("page SQL lacks %q", want)
		}
	}
	var row searchRow
	if err := json.Unmarshal([]byte(`{"id":"a","featured":true,"card":{"company":"Tinsmith Labs","chips":["Remote"],"period":"year"}}`), &row); err != nil {
		t.Fatal(err)
	}
	if !row.Featured || row.Card == nil || row.Card.Company != "Tinsmith Labs" || row.Card.Period != "year" {
		t.Errorf("row = %+v", row)
	}
}
