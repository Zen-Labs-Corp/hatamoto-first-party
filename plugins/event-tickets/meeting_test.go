package main

import (
	"strings"
	"testing"
)

func TestMeetingPoint(t *testing.T) {
	full := map[string]any{"meeting_point": map[string]any{
		"name": " Lighthouse steps ", "address": "Quay Street 4", "directions": "Look for the green flag", "map_query": "Quay St 4"}}
	m := meetingPoint(full)
	if m.Name != "Lighthouse steps" || m.Address != "Quay Street 4" || m.Directions != "Look for the green flag" || m.MapQuery != "Quay St 4" || m.empty() {
		t.Errorf("full = %+v", m)
	}
	if got := m.text(); got != "Lighthouse steps, Quay Street 4" {
		t.Errorf("text = %q", got)
	}
	for name, attrs := range map[string]map[string]any{
		"missing":  {},
		"nil":      nil,
		"a string": {"meeting_point": "Quay Street 4"},
		"number":   {"meeting_point": map[string]any{"name": 7, "address": 1.5}},
	} {
		if m := meetingPoint(attrs); !m.empty() || m.text() != "" || m.mapURL() != "" {
			t.Errorf("%s: %+v", name, m)
		}
	}
	m = meetingPoint(map[string]any{"meeting_point": map[string]any{"name": "A\x00B\nC", "address": strings.Repeat("é", 400)}})
	if m.Name != "A B C" || len([]rune(m.Address)) != meetMaxRunes {
		t.Errorf("control/cap = %q %d", m.Name, len([]rune(m.Address)))
	}
}

func TestMeetMapURL(t *testing.T) {
	m := meetPoint{Address: "Quay Street 4", MapQuery: "a b&c#d"}
	if got, want := m.mapURL(), "https://www.openstreetmap.org/search?query=a+b%26c%23d"; got != want {
		t.Errorf("mapURL = %q, want %q", got, want)
	}
	m.MapQuery = ""
	if got, want := m.mapURL(), "https://www.openstreetmap.org/search?query=Quay+Street+4"; got != want {
		t.Errorf("address fallback = %q, want %q", got, want)
	}
	if got := (meetPoint{Name: "Only a name"}).mapURL(); got != "" {
		t.Errorf("empty = %q", got)
	}
}
