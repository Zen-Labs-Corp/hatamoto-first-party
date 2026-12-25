package main

import (
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// gridRoom is one column of the table.
type gridRoom struct{ key, name string }

// buildGrid builds the agenda_grid content for one day. It is pure: day and
// track come from the page query and are checked against the schedule, so an
// unknown day shows the first one and an unknown track shows all of them.
// Every value the template prints is a string, and ranges nest two deep at
// most (rows, then cells).
func buildGrid(rows []publicRow, s settings, day, track string) map[string]any {
	var days []string
	for _, r := range rows {
		if !slices.Contains(days, r.Day) {
			days = append(days, r.Day)
		}
	}
	sort.Strings(days)
	if !slices.Contains(days, day) {
		day = ""
		if len(days) > 0 {
			day = days[0]
		}
	}
	trackNames := scheduleTracks(rows, s)
	track = canonicalTrack(trackNames, track)

	var dayRows []publicRow
	for _, r := range rows {
		if r.Day == day {
			dayRows = append(dayRows, r)
		}
	}
	sort.SliceStable(dayRows, func(i, j int) bool { return dayRows[i].StartMin < dayRows[j].StartMin })
	var visible []publicRow
	for _, r := range dayRows {
		if r.Kind == "break" || track == "" || strings.EqualFold(strings.TrimSpace(r.Track), track) {
			visible = append(visible, r)
		}
	}

	rooms := gridRooms(dayRows, s)
	grid, items := placeRows(visible, rooms, s)

	caption := "Agenda"
	if day != "" {
		caption = "Agenda for " + longDayLabel(day)
	}
	roomList := make([]map[string]any, 0, len(rooms))
	for _, r := range rooms {
		roomList = append(roomList, map[string]any{"name": r.name})
	}
	return map[string]any{
		"caption":   caption,
		"empty":     len(rows) == 0,
		"capped":    false,
		"day_empty": len(visible) == 0,
		"days":      dayLinks(days, day, track),
		"tracks":    trackLinks(trackNames, s, day, track),
		"rooms":     roomList,
		"rows":      grid,
		"items":     items,
	}
}

// scheduleTracks lists the tracks the sessions use: listed ones in setting
// order, then the others in first-seen order.
func scheduleTracks(rows []publicRow, s settings) (names []string) {
	seen := map[string]bool{}
	var unlisted []string
	for _, r := range rows {
		if r.Kind == "break" || strings.TrimSpace(r.Track) == "" {
			continue
		}
		name, _, listed := s.trackIndex(r.Track)
		if seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		if !listed {
			unlisted = append(unlisted, name)
		}
	}
	for _, t := range s.Tracks {
		if seen[strings.ToLower(t.Name)] {
			names = append(names, t.Name)
		}
	}
	return append(names, unlisted...)
}

// canonicalTrack matches the query value to a track in the schedule, "" for none.
func canonicalTrack(names []string, q string) string {
	q = strings.TrimSpace(q)
	for _, n := range names {
		if strings.EqualFold(n, q) {
			return n
		}
	}
	return ""
}

func gridHref(day, track string) string {
	h := "?day=" + url.QueryEscape(day)
	if track != "" {
		h += "&track=" + url.QueryEscape(track)
	}
	return h
}

func dayLinks(days []string, day, track string) []map[string]any {
	out := make([]map[string]any, 0, len(days))
	for _, d := range days {
		cur := "false"
		if d == day {
			cur = "page"
		}
		out = append(out, map[string]any{"label": longDayLabel(d), "href": gridHref(d, track), "current": cur})
	}
	return out
}

func trackLinks(names []string, s settings, day, track string) []map[string]any {
	out := []map[string]any{}
	if len(names) == 0 {
		return out
	}
	all := "false"
	if track == "" {
		all = "true"
	}
	out = append(out, map[string]any{"label": "All tracks", "href": gridHref(day, ""), "current": all, "colour": ""})
	for _, n := range names {
		_, colour, _ := s.trackIndex(n)
		cur := "false"
		if n == track {
			cur = "true"
		}
		out = append(out, map[string]any{"label": n, "href": gridHref(day, n), "current": cur, "colour": colour})
	}
	return out
}

// gridRooms are the columns of a day: the listed rooms that occur, then the
// others in first-seen order; sessions without a room share one more column.
// A day with no room at all has a single column.
func gridRooms(dayRows []publicRow, s settings) []gridRoom {
	seen := map[string]bool{}
	var unlisted []string
	roomless := false
	for _, r := range dayRows {
		if r.Kind == "break" {
			continue
		}
		name, listed := s.roomIndex(r.Room)
		if name == "" {
			roomless = true
			continue
		}
		if !seen[strings.ToLower(name)] {
			seen[strings.ToLower(name)] = true
			if !listed {
				unlisted = append(unlisted, name)
			}
		}
	}
	var rooms []gridRoom
	for _, r := range s.Rooms {
		if seen[strings.ToLower(r)] {
			rooms = append(rooms, gridRoom{strings.ToLower(r), r})
		}
	}
	for _, r := range unlisted {
		rooms = append(rooms, gridRoom{strings.ToLower(r), r})
	}
	switch {
	case len(rooms) == 0:
		return []gridRoom{{"", "Sessions"}}
	case roomless:
		rooms = append(rooms, gridRoom{"", "Other"})
	}
	return rooms
}

type slot struct {
	used   bool
	anchor *publicRow
	span   int // rows covered, on the anchor
}

// placeRows lays the rows out on the table and builds the phone list.
func placeRows(visible []publicRow, rooms []gridRoom, s settings) ([]map[string]any, []map[string]any) {
	var times []int
	for _, r := range visible {
		if !slices.Contains(times, r.StartMin) {
			times = append(times, r.StartMin)
		}
	}
	sort.Ints(times)
	timeIdx := func(min int) int { return slices.Index(times, min) }
	colOf := func(r publicRow) int {
		name, _ := s.roomIndex(r.Room)
		key := strings.ToLower(name)
		for i, rm := range rooms {
			if rm.key == key {
				return i
			}
		}
		return 0
	}
	slots := make([][]slot, len(times))
	for i := range slots {
		slots[i] = make([]slot, len(rooms))
	}
	type item struct {
		min, col int
		m        map[string]any
	}
	var items []item
	for i := range visible {
		r := visible[i]
		first, last := timeIdx(r.StartMin), timeIdx(r.StartMin)
		for j, t := range times {
			if t >= r.StartMin && t < r.EndMin {
				last = j
			}
		}
		c0, c1 := 0, len(rooms)-1
		if r.Kind != "break" {
			c0 = colOf(r)
			c1 = c0
		}
		free := true
		for y := first; y <= last && free; y++ {
			for x := c0; x <= c1; x++ {
				if slots[y][x].used {
					free = false
					break
				}
			}
		}
		col := c0
		items = append(items, item{r.StartMin, col, listItem(r, "")})
		if !free {
			continue
		}
		for y := first; y <= last; y++ {
			for x := c0; x <= c1; x++ {
				slots[y][x].used = true
			}
			if y > first {
				later := listItem(r, "true")
				later["time"] = hhmm(times[y])
				items = append(items, item{times[y], col, later})
			}
		}
		slots[first][c0].anchor, slots[first][c0].span = &visible[i], last-first+1
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].min != items[j].min {
			return items[i].min < items[j].min
		}
		return items[i].col < items[j].col
	})
	list := make([]map[string]any, 0, len(items))
	for _, it := range items {
		list = append(list, it.m)
	}

	grid := make([]map[string]any, 0, len(times))
	for y, t := range times {
		cells := []map[string]any{}
		for x := 0; x < len(rooms); x++ {
			sl := slots[y][x]
			switch {
			case sl.anchor != nil:
				colspan := 1
				if sl.anchor.Kind == "break" {
					colspan = len(rooms)
				}
				cells = append(cells, gridCell(*sl.anchor, s, colspan, sl.span))
				x += colspan - 1
			case sl.used:
			default:
				cells = append(cells, map[string]any{"kind": "empty", "title": "", "url": "", "meta": "", "speakers": "",
					"colspan": "1", "rowspan": "1", "colour": "", "ics": "", "id": ""})
			}
		}
		grid = append(grid, map[string]any{"time": hhmm(t), "cells": cells})
	}
	return grid, list
}

func rowMeta(r publicRow) string {
	var parts []string
	if r.Format != "" {
		parts = append(parts, r.Format)
	}
	if r.Track != "" {
		parts = append(parts, r.Track)
	}
	return strings.Join(parts, " · ")
}

func speakerNames(r publicRow) string {
	names := make([]string, 0, len(r.Speakers))
	for _, sp := range r.Speakers {
		names = append(names, sp.Name)
	}
	return strings.Join(names, ", ")
}

func sessionICS(r publicRow) string {
	if !slugRe.MatchString(r.Slug) {
		return ""
	}
	return "/p/agenda/session/" + r.Slug + ".ics"
}

func gridCell(r publicRow, s settings, colspan, rowspan int) map[string]any {
	kind, colour, meta, speakers, ics, id := "break", "", "", "", "", ""
	if r.Kind != "break" {
		kind, id = "session", starID(r.EntryID)
		_, colour, _ = s.trackIndex(r.Track)
		meta, speakers, ics = rowMeta(r), speakerNames(r), sessionICS(r)
	}
	return map[string]any{"kind": kind, "title": r.Title, "url": r.URL, "meta": meta, "speakers": speakers,
		"colspan": strconv.Itoa(colspan), "rowspan": strconv.Itoa(rowspan), "colour": colour, "ics": ics, "id": id}
}

func listItem(r publicRow, continues string) map[string]any {
	kind, id := "session", starID(r.EntryID)
	if r.Kind == "break" {
		kind, id = "break", ""
	}
	return map[string]any{"time": hhmm(r.StartMin), "room": r.Room, "title": r.Title, "url": r.URL,
		"speakers": speakerNames(r), "meta": rowMeta(r), "kind": kind, "continues": continues, "id": id}
}
