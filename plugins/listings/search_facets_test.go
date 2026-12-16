package main

import (
	"slices"
	"strings"
	"testing"
)

func facetProps() map[string]any {
	return map[string]any{"filters": []any{
		fm("key", "f1", "attr", "brand_zq", "options", "auto"),
		fm("key", "f2", "attr", "series_zq", "options", "auto", "depends_on", "f1"),
		fm("key", "f3", "attr", "size_zq.value_zq", "kind", "max", "options", "auto"),
		fm("key", "f4", "attr", "year_zq", "kind", "min", "options", "auto"),
	}}
}

func facetBuild(t *testing.T, vals map[string]string) (searchSpec, searchQuery, searchSQL) {
	t.Helper()
	s := defaultSettings()
	spec := parseSpec(facetProps(), s)
	q := readQuery(vals, spec, nil)
	return spec, q, buildSearch(spec, q, s, false)
}

func TestFacetSQLBindsEverything(t *testing.T) {
	spec, _, b := facetBuild(t, map[string]string{"f1": "x'); drop", "f3": "5"})
	for _, live := range []bool{false, true} {
		sql, args := facetSQL(spec, b, live)
		for _, w := range []string{"brand_zq", "series_zq", "size_zq", "value_zq", "year_zq", "drop"} {
			if strings.Contains(sql, w) {
				t.Errorf("live=%v: %q in SQL text", live, w)
			}
		}
		assertGuardWords(t, sql)
		for _, want := range []any{"brand_zq", "series_zq", "{size_zq,value_zq}", "year_zq"} {
			if !slices.Contains(args, want) {
				t.Errorf("live=%v: args lack %v", live, want)
			}
		}
		if live != slices.Contains(args, any("x'); drop")) {
			t.Errorf("live=%v: visitor value in args: %v", live, slices.Contains(args, any("x'); drop")))
		}
		if !contains(sql, "jsonb_typeof(") || contains(sql, "'{size") {
			t.Errorf("sql = %s", sql)
		}
	}
}

func TestFacetSQLLiveExclusions(t *testing.T) {
	spec, _, b := facetBuild(t, map[string]string{"f1": "Brand A", "f2": "Series B", "f4": "2016"})
	sql, args := facetSQL(spec, b, true)
	count := func(v string) int {
		n := 0
		for _, a := range args {
			if a == v {
				n++
			}
		}
		return n
	}
	// f1 (parent) sees neither f1 nor f2; f2 (child) sees f1; f3 and f4 see f1 and f2.
	if got := count("Brand A"); got != 3 { // f2, f3, f4
		t.Errorf("Brand A bound %d times, want 3\n%s", got, sql)
	}
	if got := count("Series B"); got != 2 { // f3, f4
		t.Errorf("Series B bound %d times, want 2", got)
	}
	if got := count("2016"); got != 3 { // f1, f2, f3
		t.Errorf("2016 bound %d times, want 3", got)
	}
}

func TestFacetSQLNoAuto(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(map[string]any{"filters": []any{fm("key", "f1", "attr", "style", "options", []any{"semi"})}}, s)
	if sql, args := facetSQL(spec, buildSearch(spec, readQuery(nil, spec, nil), s, false), true); sql != "" || args != nil {
		t.Errorf("sql = %q", sql)
	}
	if sql, _ := orphanSQL(spec, searchQuery{}, searchSQL{}); sql != "" {
		t.Errorf("orphan sql = %q", sql)
	}
}

func TestOrphanSQL(t *testing.T) {
	spec, q, b := facetBuild(t, map[string]string{"f1": "Brand A", "f2": "Series B"})
	sql, args := orphanSQL(spec, q, b)
	if !contains(sql, "'f2', EXISTS(") || contains(sql, "Series B") || contains(sql, "series_zq") {
		t.Errorf("sql = %s", sql)
	}
	if !slices.Contains(args, any("Series B")) || !slices.Contains(args, any("Brand A")) {
		t.Errorf("args = %v", args)
	}
	assertGuardWords(t, sql)
	spec, q, b = facetBuild(t, map[string]string{"f2": "Series B"})
	if sql, _ := orphanSQL(spec, q, b); sql != "" {
		t.Errorf("orphan sql without parent = %q", sql)
	}
}
