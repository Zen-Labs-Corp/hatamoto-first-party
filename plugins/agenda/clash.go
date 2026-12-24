package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const maxClashes = 200

// clash is one problem on the agenda: two sessions in one room at once, or a
// speaker in two sessions at once.
type clash struct {
	Kind       string   `json:"kind"` // "room" or "speaker"
	Day        string   `json:"day"`  // YYYY-MM-DD
	At         string   `json:"at"`   // HH:MM
	Room       string   `json:"room,omitempty"`
	Minutes    int      `json:"minutes"`
	Speaker    string   `json:"speaker,omitempty"` // display name
	SessionIDs []string `json:"session_ids"`
	Text       string   `json:"text"`
}

func hhmm(min int) string { return fmt.Sprintf("%02d:%02d", min/60, min%60) }

// weekday is the short weekday of a YYYY-MM-DD day, empty when it is not one.
func weekday(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return t.Format("Mon")
}

// dayLabel is a short label for a YYYY-MM-DD day, like "Thu 3 Jun".
func dayLabel(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.Format("Mon 2 Jan")
}

func scheduled(r sessionRow) bool {
	return r.Day != nil && r.StartMin != nil && r.EndMin != nil && *r.EndMin > *r.StartMin && r.Kind != "break"
}

// findClashes compares the scheduled sessions of each day, two at a time. A
// break never clashes. Back-to-back sessions do not overlap. speakerNames maps
// a speaker entry id to a display name. The result is sorted and holds at
// most maxClashes entries.
func findClashes(rows []sessionRow, s settings, speakerNames map[string]string) []clash {
	// Each translation of a session is its own entry; compare within one locale only.
	type dayLocale struct{ day, locale string }
	byDay := map[dayLocale][]sessionRow{}
	for _, r := range rows {
		if scheduled(r) {
			k := dayLocale{*r.Day, r.Locale}
			byDay[k] = append(byDay[k], r)
		}
	}
	out := []clash{}
	for key, list := range byDay {
		day := key.day
		for i := range list {
			for j := i + 1; j < len(list); j++ {
				a, b := list[i], list[j]
				if *a.StartMin >= *b.EndMin || *b.StartMin >= *a.EndMin {
					continue
				}
				start := max(*a.StartMin, *b.StartMin)
				minutes := min(*a.EndMin, *b.EndMin) - start
				ids := []string{a.EntryID, b.EntryID}
				slices.Sort(ids)
				at := hhmm(start)
				when := weekday(day) + " " + at

				roomA, _ := s.roomIndex(a.Room)
				roomB, _ := s.roomIndex(b.Room)
				if roomA != "" && strings.EqualFold(roomA, roomB) {
					out = append(out, clash{Kind: "room", Day: day, At: at, Room: roomA, Minutes: minutes, SessionIDs: ids,
						Text: fmt.Sprintf("%s, %s: two sessions overlap by %d %s.", roomA, when, minutes, plural(minutes, "minute"))})
				}
				for _, id := range a.SpeakerIDs {
					if !slices.Contains(b.SpeakerIDs, id) {
						continue
					}
					name := speakerNames[id]
					if name == "" {
						name = "A speaker"
					}
					text := fmt.Sprintf("%s speaks in two rooms at %s.", name, when)
					if strings.EqualFold(roomA, roomB) {
						text = fmt.Sprintf("%s is in two sessions at %s.", name, when)
					}
					out = append(out, clash{Kind: "speaker", Day: day, At: at, Minutes: minutes, Speaker: name, SessionIDs: ids, Text: text})
				}
			}
		}
	}
	slices.SortFunc(out, func(x, y clash) int {
		return strings.Compare(
			strings.Join([]string{x.Day, x.At, x.Kind, x.Room, x.Speaker, strings.Join(x.SessionIDs, ",")}, "\x00"),
			strings.Join([]string{y.Day, y.At, y.Kind, y.Room, y.Speaker, strings.Join(y.SessionIDs, ",")}, "\x00"))
	})
	if len(out) > maxClashes {
		out = out[:maxClashes]
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
