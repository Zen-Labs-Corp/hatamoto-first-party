package main

import "testing"

const (
	idA = "0123456789abcdef0123456789abcdef"
	idB = "11111111111111111111111111111111"
	idC = "22222222222222222222222222222222"
)

func TestStarID(t *testing.T) {
	for in, want := range map[string]string{
		"01234567-89ab-cdef-0123-456789abcdef": idA,
		"0123456789ABCDEF0123456789ABCDEF":     idA,
		idB:                                    idB,
		"abc":                                  "",
		"0123456789abcdef0123456789abcdeg":     "",
		"":                                     "",
	} {
		if got := starID(in); got != want {
			t.Errorf("starID(%q) = %q, want %q", in, got, want)
		}
	}
}

func mrow(id, day string, start, end int, room, kind, locale string) publicRow {
	return publicRow{EntryID: id, Title: "T" + id[:2], URL: "/s/" + id[:2], Day: day, StartMin: start, EndMin: end,
		Room: room, Kind: kind, Locale: locale}
}

func TestBuildMine(t *testing.T) {
	rows := []publicRow{
		mrow(idC, "2026-06-04", 600, 660, "B", "session", "fr"),
		mrow(idB, "2026-06-03", 600, 660, "B", "session", "en"),
		mrow(idA, "2026-06-03", 570, 630, "A", "session", "en"),
		mrow("22222222222222222222222222222223", "2026-06-03", 500, 560, "", "break", "en"),
		mrow("short", "2026-06-03", 400, 450, "A", "session", "en"),
	}
	c := buildMine(rows, false)
	if c["mine"] != true || c["empty"] != false || c["capped"] != false || c["complete"] != "true" {
		t.Fatalf("flags: %v", c)
	}
	days := c["days"].([]map[string]any)
	if len(days) != 2 {
		t.Fatalf("days = %d, want 2", len(days))
	}
	first := days[0]["items"].([]map[string]any)
	if len(first) != 2 || first[0]["id"] != idA || first[1]["id"] != idB {
		t.Fatalf("first day items: %v", first)
	}
	if first[0]["start"] != "570" || first[0]["end"] != "630" || first[0]["time"] != "09:30-10:30" || first[0]["day"] != "2026-06-03" {
		t.Errorf("item: %v", first[0])
	}
	if got := days[1]["items"].([]map[string]any); len(got) != 1 || got[0]["id"] != idC {
		t.Errorf("second day items: %v", got)
	}
	if rows[0].EntryID != idC {
		t.Error("input rows were reordered")
	}
}

func TestBuildMineCappedAndEmpty(t *testing.T) {
	c := buildMine([]publicRow{mrow(idA, "2026-06-03", 570, 630, "A", "session", "en")}, true)
	if c["complete"] != "false" || c["capped"] != true {
		t.Errorf("capped: %v", c)
	}
	e := buildMine(nil, false)
	if e["empty"] != true || e["complete"] != "false" || len(e["days"].([]map[string]any)) != 0 {
		t.Errorf("empty: %v", e)
	}
}

func TestGridCarriesStarIDs(t *testing.T) {
	rows := []publicRow{gsess(idA, "Main", "", 570, 630), gsess("short", "Main", "", 700, 760), gbrk(idB, "Lunch", 630, 700)}
	rows[0].Slug = "a"
	g := buildGrid(rows, settings{}, "", "")
	cellIDs := map[string]string{}
	for _, row := range g["rows"].([]map[string]any) {
		for _, c := range row["cells"].([]map[string]any) {
			cellIDs[c["title"].(string)] = c["id"].(string)
		}
	}
	if cellIDs["T "+idA] != idA || cellIDs["T short"] != "" || cellIDs["Lunch"] != "" {
		t.Errorf("cell ids: %v", cellIDs)
	}
	itemIDs := map[string]string{}
	for _, it := range g["items"].([]map[string]any) {
		itemIDs[it["title"].(string)] = it["id"].(string)
	}
	if itemIDs["T "+idA] != idA || itemIDs["Lunch"] != "" {
		t.Errorf("item ids: %v", itemIDs)
	}
}
