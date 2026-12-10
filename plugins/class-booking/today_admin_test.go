package main

import (
	"net/http"
	"testing"
)

func TestTodayBadDay(t *testing.T) {
	newFakeHost(t)
	for _, day := range []string{"tomorrow", "2026-13-01", "1999-01-01", "2026-1-1"} {
		if code, _ := adminGet(t, "/admin/today", nil, asEditor, map[string][]string{"day": {day}}); code != http.StatusBadRequest {
			t.Errorf("day %q: %d, want 400", day, code)
		}
	}
}

func TestTodaySQLGuardWords(t *testing.T) { assertGuardWords(t, todaySQL) }

// TestTodayDayBounds: the local day, not the UTC day, is what is asked for.
func TestTodayDayBounds(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Pacific/Auckland"}`
	h.answer = func(call) (string, error) { return `[]`, nil }
	code, body := adminGet(t, "/admin/today", nil, asEditor, map[string][]string{"day": {"2030-06-15"}})
	if code != http.StatusOK || body["prev"] != "2030-06-14" || body["next"] != "2030-06-16" {
		t.Fatalf("%d %v", code, body)
	}
	got := h.calls[len(h.calls)-1].args
	if got[0] != "2030-06-14T12:00:00Z" || got[1] != "2030-06-15T12:00:00Z" {
		t.Errorf("bounds %v", got)
	}
}
