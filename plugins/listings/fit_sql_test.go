package main

import (
	"slices"
	"strings"
	"testing"
)

func TestFitSQLWithinDays(t *testing.T) {
	f := map[string]any{"key": "f6", "kind": "within_days", "options": []any{1.0, 7.0}}
	sql, args, _, q := kindSQL(t, f, map[string]string{"f6": "7"})
	if q.Vals["f6"] != "7" {
		t.Fatalf("vals = %v", q.Vals)
	}
	if !contains(sql, "listed_at >= now() - make_interval(days => $") || !contains(sql, "::text::int") {
		t.Errorf("sql = %s", sql)
	}
	if !slices.Contains(args, any("7")) {
		t.Errorf("args = %v", args)
	}
	assertGuardWords(t, sql)
}

func TestFitSQLRangeAtLeast(t *testing.T) {
	f := map[string]any{"key": "f5", "kind": "range_at_least", "attr": "lo.v", "attr_max": "hi"}
	sql, args, _, _ := kindSQL(t, f, map[string]string{"f5": "40000"})
	if !contains(sql, "COALESCE((CASE WHEN jsonb_typeof(") || !contains(sql, ">= $") {
		t.Errorf("sql = %s", sql)
	}
	for _, want := range []any{"hi", "{lo,v}", "40000"} {
		if !slices.Contains(args, want) {
			t.Errorf("args %v miss %v", args, want)
		}
	}
	if strings.Contains(sql, "40000") || strings.Contains(sql, "lo") && strings.Contains(sql, "{lo") {
		t.Errorf("a value reached the SQL text: %s", sql)
	}
	assertGuardWords(t, sql)
}

func TestFitSQLMultiBindsBothForms(t *testing.T) {
	f := map[string]any{"key": "type", "kind": "multi", "attr": "regions.list", "options": []any{"uk", "eu", "us"}}
	sql, args, _, q := kindSQL(t, f, map[string]string{"type": "uk,us"})
	if q.Vals["type"] != "uk,us" {
		t.Fatalf("vals = %v", q.Vals)
	}
	if n := strings.Count(sql, "facets @> $"); n != 8 {
		t.Errorf("containment tests = %d, want 8 (2 values x scalar and array, in the count and the page): %s", n, sql)
	}
	for _, want := range []any{
		`{"regions":{"list":"uk"}}`, `{"regions":{"list":["uk"]}}`,
		`{"regions":{"list":"us"}}`, `{"regions":{"list":["us"]}}`,
	} {
		if !slices.Contains(args, want) {
			t.Errorf("args %v miss %v", args, want)
		}
	}
	if contains(sql, "uk") || contains(sql, "regions") {
		t.Errorf("a value reached the SQL text: %s", sql)
	}
	assertGuardWords(t, sql)
}

func TestFitSQLRejectsUnlistedValues(t *testing.T) {
	f := map[string]any{"key": "type", "kind": "multi", "attr": "regions", "options": []any{"uk", "eu"}}
	_, _, _, q := kindSQL(t, f, map[string]string{"type": "uk,'; DROP TABLE x"})
	if len(q.Vals) != 0 {
		t.Errorf("vals = %v", q.Vals)
	}
}
