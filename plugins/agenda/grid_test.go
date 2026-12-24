package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func gridSettings() settings {
	s := defaultSettings()
	s.Rooms = []string{"Main", "Studio", "Lab"}
	s.Tracks = []track{{"Frontend", "#0a0a0a"}, {"Data", ""}}
	return s
}

func gsess(id, room, track string, start, end int) publicRow {
	return publicRow{EntryID: id, Slug: id, Title: "T " + id, URL: "/s/" + id, Day: "2026-06-03", StartMin: start, EndMin: end,
		Room: room, Track: track, Format: "Talk", Kind: "session", Speakers: []speakerRef{{Name: "Ann", URL: "/p/ann"}}}
}

func gbrk(id, title string, start, end int) publicRow {
	return publicRow{EntryID: id, Title: title, Day: "2026-06-03", StartMin: start, EndMin: end, Kind: "break"}
}

func mockupRows() []publicRow {
	return []publicRow{
		gbrk("b1", "Registration", 510, 570),
		gsess("k", "Main", "Frontend", 570, 630),
		gsess("a", "Main", "Frontend", 630, 675),
		gsess("b", "Studio", "Data", 630, 720), // spans the 11:15 row
		gsess("c", "Lab", "Data", 630, 675),
		gsess("d", "Main", "Frontend", 675, 720),
		gbrk("b2", "Lunch", 720, 780),
	}
}

func cellsOf(g map[string]any, i int) []map[string]any {
	return g["rows"].([]map[string]any)[i]["cells"].([]map[string]any)
}

func TestGridMockupDay(t *testing.T) {
	g := buildGrid(mockupRows(), gridSettings(), "2026-06-03", "")
	rows := g["rows"].([]map[string]any)
	if len(rows) != 5 { // starts 08:30 09:30 10:30 11:15 12:00
		t.Fatalf("rows = %d", len(rows))
	}
	first := cellsOf(g, 0)
	if len(first) != 1 || first[0]["kind"] != "break" || first[0]["colspan"] != "3" || first[0]["title"] != "Registration" {
		t.Errorf("break row = %+v", first)
	}
	r630 := cellsOf(g, 2)
	if len(r630) != 3 || r630[1]["title"] != "T b" || r630[1]["rowspan"] != "2" || r630[0]["rowspan"] != "1" {
		t.Errorf("10:30 row = %+v", r630)
	}
	if r630[1]["meta"] != "Talk · Data" || r630[1]["speakers"] != "Ann" || r630[1]["ics"] != "/p/agenda/session/b.ics" {
		t.Errorf("session cell = %+v", r630[1])
	}
	r675 := cellsOf(g, 3) // Studio is covered by the workshop: Main session, Lab empty
	if len(r675) != 2 || r675[0]["title"] != "T d" || r675[1]["kind"] != "empty" {
		t.Errorf("11:15 row = %+v", r675)
	}
	last := cellsOf(g, 4)
	if len(last) != 1 || last[0]["colspan"] != "3" {
		t.Errorf("lunch row = %+v", last)
	}
	continues := 0
	for _, it := range g["items"].([]map[string]any) {
		if it["continues"] == "true" {
			continues++
			if it["time"] != "11:15" || it["title"] != "T b" {
				t.Errorf("continues item = %+v", it)
			}
		}
	}
	if continues != 1 {
		t.Errorf("continues items = %d", continues)
	}
	if g["caption"] != "Agenda for Wed 3 June" || g["empty"] != false {
		t.Errorf("caption/empty = %v %v", g["caption"], g["empty"])
	}
	if cols := g["rooms"].([]map[string]any); len(cols) != 3 || cols[0]["name"] != "Main" || cols[2]["name"] != "Lab" {
		t.Errorf("rooms = %+v", cols)
	}
}

func TestGridUnlistedRoomLast(t *testing.T) {
	rows := []publicRow{gsess("a", "Annex", "", 600, 660), gsess("b", "Lab", "", 600, 660)}
	g := buildGrid(rows, gridSettings(), "", "")
	cols := g["rooms"].([]map[string]any)
	if len(cols) != 2 || cols[0]["name"] != "Lab" || cols[1]["name"] != "Annex" {
		t.Errorf("rooms = %+v", cols)
	}
	if c := cellsOf(g, 0); c[1]["title"] != "T a" {
		t.Errorf("cells = %+v", c)
	}
}

func TestGridTrackFilterKeepsBreaks(t *testing.T) {
	g := buildGrid(mockupRows(), gridSettings(), "2026-06-03", "frontend")
	titles := map[string]bool{}
	for i := range g["rows"].([]map[string]any) {
		for _, c := range cellsOf(g, i) {
			titles[c["title"].(string)] = true
		}
	}
	if titles["T b"] || titles["T c"] || !titles["T a"] || !titles["Lunch"] || !titles["Registration"] {
		t.Errorf("titles = %v", titles)
	}
	tr := g["tracks"].([]map[string]any)
	if len(tr) != 3 || tr[0]["current"] != "false" || tr[1]["label"] != "Frontend" || tr[1]["current"] != "true" ||
		tr[1]["colour"] != "#0a0a0a" || tr[2]["current"] != "false" {
		t.Errorf("tracks = %+v", tr)
	}
	if d := g["days"].([]map[string]any); d[0]["current"] != "page" || d[0]["href"] != "?day=2026-06-03&track=Frontend" {
		t.Errorf("days = %+v", d)
	}
	if all := buildGrid(mockupRows(), gridSettings(), "", "nope")["tracks"].([]map[string]any); all[0]["current"] != "true" {
		t.Errorf("unknown track did not fall back: %+v", all)
	}
}

func TestGridUnknownDayFallsBack(t *testing.T) {
	rows := append(mockupRows(), publicRow{EntryID: "z", Title: "Later", Day: "2026-06-04", StartMin: 600, EndMin: 660, Kind: "session"})
	g := buildGrid(rows, gridSettings(), "bogus", "")
	d := g["days"].([]map[string]any)
	if len(d) != 2 || d[0]["current"] != "page" || d[1]["current"] != "false" || d[1]["label"] != "Thu 4 June" {
		t.Errorf("days = %+v", d)
	}
	if g["caption"] != "Agenda for Wed 3 June" {
		t.Errorf("caption = %v", g["caption"])
	}
	if g2 := buildGrid(rows, gridSettings(), "2026-06-04", ""); g2["caption"] != "Agenda for Thu 4 June" {
		t.Errorf("caption = %v", g2["caption"])
	}
}

func TestGridEmpty(t *testing.T) {
	g := buildGrid(nil, gridSettings(), "x", "y")
	if g["empty"] != true || len(g["rows"].([]map[string]any)) != 0 || len(g["days"].([]map[string]any)) != 0 {
		t.Errorf("grid = %+v", g)
	}
}

func TestGridHrefEscaped(t *testing.T) {
	rows := []publicRow{gsess("a", "Main", "A&B", 600, 660)}
	g := buildGrid(rows, gridSettings(), "2026-06-03", "")
	if tr := g["tracks"].([]map[string]any); tr[1]["href"] != "?day=2026-06-03&track=A%26B" {
		t.Errorf("tracks = %+v", tr)
	}
}

func TestGridClashGoesToListOnly(t *testing.T) {
	rows := []publicRow{gsess("a", "Main", "", 600, 660), gsess("b", "Main", "", 600, 660)}
	g := buildGrid(rows, gridSettings(), "", "")
	if c := cellsOf(g, 0); len(c) != 1 || c[0]["title"] != "T a" {
		t.Errorf("cells = %+v", c)
	}
	if items := g["items"].([]map[string]any); len(items) != 2 {
		t.Errorf("items = %d", len(items))
	}
}

func TestGridJSONRoundTrip(t *testing.T) {
	g := buildGrid(mockupRows(), gridSettings(), "", "Data")
	raw, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(back)
	var a, b any
	_ = json.Unmarshal(raw, &a)
	_ = json.Unmarshal(again, &b)
	if !reflect.DeepEqual(a, b) {
		t.Error("round trip changed the content")
	}
	for _, k := range []string{"caption", "empty", "capped", "days", "tracks", "rooms", "rows", "items"} {
		if _, ok := back[k]; !ok {
			t.Errorf("missing key %s", k)
		}
	}
	cell := back["rows"].([]any)[0].(map[string]any)["cells"].([]any)[0].(map[string]any)
	for _, k := range []string{"kind", "title", "url", "meta", "speakers", "colspan", "rowspan", "colour", "ics"} {
		if _, ok := cell[k]; !ok {
			t.Errorf("cell misses %s", k)
		}
	}
}
