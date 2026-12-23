package main

import (
	"errors"
	"strings"
	"testing"
)

func TestCleanPostcode(t *testing.T) {
	for in, want := range map[string]string{
		"kf3 2pl":    "KF3 2PL",
		" kf3-2pl ":  "KF3 2PL",
		"kf3\t\t2pl": "KF3 2PL",
		"<b>x</b>":   "B X B",
		"":           "",
		"  --  ":     "",
	} {
		if got := cleanPostcode(in); got != want {
			t.Errorf("cleanPostcode(%q) = %q, want %q", in, got, want)
		}
	}
	if got := cleanPostcode(strings.Repeat("a", 40)); len(got) > maxPostcodeBytes || got == "" {
		t.Errorf("long input = %q", got)
	}
	if got := cleanPostcode("abcdefghi jk"); got != "ABCDEFGHI" {
		t.Errorf("cut at a space = %q", got)
	}
}

func TestNormalizePostcode(t *testing.T) {
	if got := normalizePostcode("Kf3 2-pl"); got != "KF32PL" {
		t.Errorf("got %q", got)
	}
	if got := outward("KF9 1AB"); got != "KF9" {
		t.Errorf("outward = %q", got)
	}
	if got := outward("KF9"); got != "KF9" {
		t.Errorf("outward = %q", got)
	}
}

func TestMatchArea(t *testing.T) {
	areas := []area{{Title: "Ashby", Prefixes: []string{"KF3"}}, {Title: "Wide", Prefixes: []string{"KF"}}}
	for key, want := range map[string]string{"KF3 2PL": "Ashby", "KF1 2AB": "Wide", "AB1": "", "": ""} {
		a, _, ok := matchArea(areas, key)
		if a.Title != want || ok != (want != "") {
			t.Errorf("matchArea(%q) = %q, %v", key, a.Title, ok)
		}
	}
	if _, p, _ := matchArea(areas, "KF3 2PL"); p != "KF3" {
		t.Errorf("prefix = %q", p)
	}
	tie := []area{{Title: "Zed", Prefixes: []string{"KF3"}}, {Title: "Alpha", Prefixes: []string{"KF3"}}}
	if a, _, _ := matchArea(tie, "KF3 1AA"); a.Title != "Alpha" {
		t.Errorf("tie = %q", a.Title)
	}
}

func TestMatchAreaDigitBoundary(t *testing.T) {
	one := []area{{Title: "One", Prefixes: []string{"KF1"}}}
	if _, _, ok := matchArea(one, "KF10 1AA"); ok {
		t.Error("KF1 must not match KF10 1AA")
	}
	if _, _, ok := matchArea(one, "KF101"); ok {
		t.Error("KF1 must not match compact KF101")
	}
	if _, _, ok := matchArea(one, "KF1 0AB"); !ok {
		t.Error("KF1 must match KF1 0AB")
	}
	both := []area{{Title: "One", Prefixes: []string{"KF1"}}, {Title: "Ten", Prefixes: []string{"KF10"}}}
	if a, _, _ := matchArea(both, "KF1 0AB"); a.Title != "One" {
		t.Errorf("KF1 0AB = %q, want One", a.Title)
	}
	if a, _, _ := matchArea(both, "KF10 1AA"); a.Title != "Ten" {
		t.Errorf("KF10 1AA = %q, want Ten", a.Title)
	}
}

func TestLoadAreas(t *testing.T) {
	h := newFakeHost(t)
	h.list = func(args map[string]any) (string, error) {
		if args["cursor"] == "c2" {
			return `{"items":[{"name":"Beta","status":"published","path":"/b","attributes":{"postcode_prefixes":["KF4"],"towns":"bad"}}],"next_cursor":""}`, nil
		}
		return `{"items":[
			{"name":"Alpha","status":"published","path":"/a","attributes":{"towns":[" Ashby ","",3,"Ashby"],"postcode_prefixes":[" kf 3 ","KF3"],"reply_time":"1 day"}},
			{"name":"Hidden","status":"draft","attributes":{"postcode_prefixes":["ZZ"]}}],"next_cursor":"c2"}`, nil
	}
	areas, err := loadAreas()
	if err != nil {
		t.Fatal(err)
	}
	if len(areas) != 2 || areas[0].Title != "Alpha" || areas[1].Title != "Beta" {
		t.Fatalf("areas = %+v", areas)
	}
	a := areas[0]
	if len(a.Prefixes) != 1 || a.Prefixes[0] != "KF3" || len(a.Towns) != 1 || a.Towns[0] != "Ashby" || a.ReplyTime != "1 day" || a.Path != "/a" {
		t.Errorf("alpha = %+v", a)
	}
	if len(h.lists) != 2 || h.lists[0]["schema_slug"] != "service-area" || h.lists[0]["status"] != "published" {
		t.Errorf("args = %v", h.lists)
	}
	if _, ok := h.lists[0]["cursor"]; ok || h.lists[1]["cursor"] != "c2" {
		t.Errorf("cursors = %v", h.lists)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("loadAreas must not touch the db")
	}
}

func TestLoadAreasError(t *testing.T) {
	h := newFakeHost(t)
	h.list = func(map[string]any) (string, error) { return "", errors.New("boom") }
	if _, err := loadAreas(); err == nil {
		t.Error("want an error")
	}
}
