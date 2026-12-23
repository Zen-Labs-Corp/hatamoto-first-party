package main

import "testing"

func TestReportParseRange(t *testing.T) {
	const today = "2026-03-15"
	cases := []struct {
		name     string
		q        map[string]string
		from, to string
		refused  bool
	}{
		{"default is 30 days with today", nil, "2026-02-14", "2026-03-15", false},
		{"both", map[string]string{"from": "2026-01-01", "to": "2026-01-31"}, "2026-01-01", "2026-01-31", false},
		{"from only runs to today", map[string]string{"from": "2026-03-01"}, "2026-03-01", "2026-03-15", false},
		{"to only runs 30 days back", map[string]string{"to": "2026-03-01"}, "2026-01-31", "2026-03-01", false},
		{"one day", map[string]string{"from": "2026-03-15", "to": "2026-03-15"}, "2026-03-15", "2026-03-15", false},
		{"366 days", map[string]string{"from": "2025-03-15", "to": "2026-03-15"}, "2025-03-15", "2026-03-15", false},
		{"367 days", map[string]string{"from": "2025-03-14", "to": "2026-03-15"}, "", "", true},
		{"from after to", map[string]string{"from": "2026-03-02", "to": "2026-03-01"}, "", "", true},
		{"bad from", map[string]string{"from": "15/03/2026"}, "", "", true},
		{"bad to", map[string]string{"to": "2026-13-01"}, "", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rg, why := parseRange(c.q, today)
			if (why != "") != c.refused {
				t.Fatalf("refusal = %q, want refused %v", why, c.refused)
			}
			if !c.refused && (rg.From != c.from || rg.To != c.to) {
				t.Errorf("range = %+v, want %s to %s", rg, c.from, c.to)
			}
		})
	}
}

func TestReportBadToday(t *testing.T) {
	if _, why := parseRange(nil, "nope"); why == "" {
		t.Error("a bad today was accepted")
	}
}
