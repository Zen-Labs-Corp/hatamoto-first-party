package main

import (
	"strings"
	"testing"
)

func TestParsePath(t *testing.T) {
	long := strings.Repeat("a", 65)
	for _, ok := range []string{"a", "a.b", "a_1.b2.c"} {
		if _, good := parsePath(ok); !good {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"a.b.c.d", "A.b", "a..b", ".a", "a.", "a.b-c", "a;drop", long, "a." + long, "a.b c", ""} {
		if _, good := parsePath(bad); good {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDottedRangeBindsPath(t *testing.T) {
	s := defaultSettings()
	props := map[string]any{"filters": []any{
		map[string]any{"key": "f1", "attr": "size_zq.value_zq", "kind": "range"},
		map[string]any{"key": "f2", "attr": "a.b.c.d", "kind": "range"},
	}}
	spec := parseSpec(props, s)
	if len(spec.Filters) != 1 {
		t.Fatalf("filters = %+v", spec.Filters)
	}
	q := readQuery(map[string]string{"f1": "5"}, spec, nil)
	b := buildSearch(spec, q, s, false)
	page, args := b.pageSQL(12, 0)
	wide, _ := b.widenSQL()
	for _, sql := range []string{page, wide} {
		if strings.Contains(sql, "size_zq") {
			t.Errorf("path in SQL text: %s", sql)
		}
		assertGuardWords(t, sql)
	}
	found := false
	for _, a := range args {
		if a == "{size_zq,value_zq}" {
			found = true
		}
	}
	if !found {
		t.Errorf("args lack the path: %v", args)
	}
}

func TestDottedSelectNestsDoc(t *testing.T) {
	doc := jsonText(nestDoc("a.b", "x"))
	if doc != `{"a":{"b":"x"}}` {
		t.Errorf("doc = %s", doc)
	}
}
