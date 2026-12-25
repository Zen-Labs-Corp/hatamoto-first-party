package main

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var starIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// starID is the id the island stores: lower case, no dashes; "" when the
// value is not a session id.
func starID(entryID string) string {
	s := strings.ToLower(strings.ReplaceAll(entryID, "-", ""))
	if !starIDRe.MatchString(s) {
		return ""
	}
	return s
}

// buildMine builds the agenda_grid content of the personal agenda: every
// scheduled session (no breaks) of all days and all locales, by day, start
// and room. The island shows the starred ones; nothing here is personal.
func buildMine(rows []publicRow, capped bool) map[string]any {
	sorted := append([]publicRow(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		if a.StartMin != b.StartMin {
			return a.StartMin < b.StartMin
		}
		if a.Room != b.Room {
			return a.Room < b.Room
		}
		return a.EntryID < b.EntryID
	})
	days := []map[string]any{}
	var items []map[string]any
	var lastDay string
	count := 0
	for _, r := range sorted {
		id := starID(r.EntryID)
		if r.Kind == "break" || id == "" {
			continue
		}
		if len(days) == 0 || r.Day != lastDay {
			items = []map[string]any{}
			days = append(days, map[string]any{"label": longDayLabel(r.Day), "items": items})
			lastDay = r.Day
		}
		item := map[string]any{"id": id, "day": r.Day, "start": strconv.Itoa(r.StartMin), "end": strconv.Itoa(r.EndMin),
			"time": hhmm(r.StartMin) + "-" + hhmm(r.EndMin), "room": r.Room, "title": r.Title, "url": r.URL}
		items = append(items, item)
		days[len(days)-1]["items"] = items
		count++
	}
	complete := "true"
	if capped || count == 0 { // an empty index is not proof that a star is stale
		complete = "false"
	}
	return map[string]any{"mine": true, "caption": "My agenda", "empty": count == 0, "capped": capped,
		"complete": complete, "days": days}
}
