package main

import (
	"slices"
	"testing"
)

func kindSQL(t *testing.T, filter map[string]any, vals map[string]string) (string, []any, searchSpec, searchQuery) {
	t.Helper()
	s := defaultSettings()
	spec := parseSpec(map[string]any{"filters": []any{filter}}, s)
	q := readQuery(vals, spec, nil)
	sql, args := buildSearch(spec, q, s, false).pageSQL(12, 0)
	return sql, args, spec, q
}

func TestKindMaxBuildsUpperBound(t *testing.T) {
	sql, args, _, _ := kindSQL(t, map[string]any{"key": "f5", "attr": "size.value", "kind": "max", "label": "Size"}, map[string]string{"f5": "50000"})
	if !contains(sql, "<= $") || contains(sql, ">= $") {
		t.Errorf("sql = %s", sql)
	}
	if !slices.Contains(args, any("{size,value}")) || !slices.Contains(args, any("50000")) {
		t.Errorf("args = %v", args)
	}
	assertGuardWords(t, sql)
}

func TestKindMinIsRange(t *testing.T) {
	a, aargs, _, _ := kindSQL(t, map[string]any{"key": "f6", "attr": "year", "kind": "min"}, map[string]string{"f6": "2016"})
	b, bargs, _, _ := kindSQL(t, map[string]any{"key": "f6", "attr": "year", "kind": "range"}, map[string]string{"f6": "2016"})
	if a != b || !slices.Equal(aargs, bargs) {
		t.Errorf("min differs from range:\n%s\n%s", a, b)
	}
}

func TestKindMaxRejectsText(t *testing.T) {
	_, _, _, q := kindSQL(t, map[string]any{"key": "f5", "attr": "size", "kind": "max"}, map[string]string{"f5": "abc"})
	if len(q.Vals) != 0 {
		t.Errorf("vals = %v", q.Vals)
	}
}

func TestAlertTitleKindMax(t *testing.T) {
	_, _, spec, q := kindSQL(t, map[string]any{"key": "f5", "attr": "size.value", "kind": "max", "label": "Size"}, map[string]string{"f5": "50000"})
	if got := alertTitle(spec, q, nil, defaultSettings()); got != "up to 50000 size" {
		t.Errorf("title = %q", got)
	}
}
