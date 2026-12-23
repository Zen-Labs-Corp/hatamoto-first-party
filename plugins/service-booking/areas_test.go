package main

import (
	"errors"
	"strings"
	"testing"
	"time"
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

func TestNormalizePostcodeAndOutward(t *testing.T) {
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

const twoAreas = `{"items":[
 {"name":"Kelford town","status":"published","attributes":{"postcode_prefixes":[" kf 1 ","KF1","KF2"]}},
 {"name":"Hidden","status":"draft","attributes":{"postcode_prefixes":["KF9"]}},
 {"name":"Kelford north","status":"published","attributes":{"postcode_prefixes":["KF3"]}}],"next_cursor":null}`

func TestCheckCoverage(t *testing.T) {
	invalidateAreas()
	t.Cleanup(invalidateAreas)
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return twoAreas, nil }
	set := defaultSettings()

	in := checkCoverage(set, "kf1 4rd")
	if !in.Active || !in.OK || in.Area != "Kelford town" || in.Prefix != "KF1" || in.Clean != "KF1 4RD" {
		t.Errorf("KF1 4RD = %+v", in)
	}
	out := checkCoverage(set, "KF9 1AB")
	if !out.Active || out.OK || out.Clean != "KF9 1AB" {
		t.Errorf("KF9 1AB (a draft area) = %+v", out)
	}
	if c := checkCoverage(set, "KF10 1AA"); c.OK {
		t.Errorf("KF1 must not cover KF10: %+v", c)
	}
	if len(h.entityCalls) != 1 {
		t.Errorf("%d reads for three checks, want 1 (snapshot)", len(h.entityCalls))
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestCheckCoverageFailsOpenAndRetries(t *testing.T) {
	invalidateAreas()
	t.Cleanup(invalidateAreas)
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return "", errors.New("unknown schema") }
	set := defaultSettings()
	set.AreaType = "no-such-type"
	if c := checkCoverage(set, "KF9 1AB"); c.Active || !c.OK || c.Clean != "KF9 1AB" {
		t.Errorf("a host error must not check: %+v", c)
	}
	h.entities = func(string, map[string]any) (string, error) { return twoAreas, nil }
	if c := checkCoverage(set, "KF9 1AB"); !c.Active || c.OK {
		t.Errorf("the failed read was cached: %+v", c)
	}
	if len(h.entityCalls) != 2 {
		t.Errorf("%d reads, want 2 (a failure is retried)", len(h.entityCalls))
	}
	for _, l := range h.logs {
		if strings.Contains(strings.ToUpper(l), "KF9") {
			t.Errorf("a log line carries the postcode: %q", l)
		}
	}
}

func TestCheckCoverageInactiveWithoutAreas(t *testing.T) {
	invalidateAreas()
	t.Cleanup(invalidateAreas)
	h := newFakeHost(t)
	set := defaultSettings()
	for name, doc := range map[string]string{
		"none":       `{"items":[],"next_cursor":null}`,
		"no prefix":  `{"items":[{"name":"A","status":"published","attributes":{}}],"next_cursor":null}`,
		"all drafts": `{"items":[{"name":"A","status":"draft","attributes":{"postcode_prefixes":["KF1"]}}],"next_cursor":null}`,
	} {
		invalidateAreas()
		h.entities = func(string, map[string]any) (string, error) { return doc, nil }
		if c := checkCoverage(set, "KF9 1AB"); c.Active || !c.OK {
			t.Errorf("%s: %+v", name, c)
		}
	}
	set.AreaType = ""
	invalidateAreas()
	if c := checkCoverage(set, "KF9 1AB"); c.Active || !c.OK {
		t.Errorf("no type: %+v", c)
	}
}

func TestCurrentAreasExpiresAndFollowsType(t *testing.T) {
	invalidateAreas()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	catalogNow = func() time.Time { return now }
	t.Cleanup(func() { catalogNow = time.Now; invalidateAreas() })
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return twoAreas, nil }
	set := defaultSettings()
	currentAreas(set)
	now = now.Add(areasTTL - time.Second)
	currentAreas(set)
	if len(h.entityCalls) != 1 {
		t.Errorf("%d reads inside the ttl", len(h.entityCalls))
	}
	now = now.Add(2 * time.Second)
	currentAreas(set)
	if len(h.entityCalls) != 2 {
		t.Errorf("%d reads after the ttl", len(h.entityCalls))
	}
	set.AreaType = "other-areas"
	currentAreas(set)
	if len(h.entityCalls) != 3 {
		t.Errorf("%d reads after a type change", len(h.entityCalls))
	}
}

func TestLoadAreas(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(_ string, args map[string]any) (string, error) {
		if args["cursor"] == "c2" {
			return `{"items":[{"name":"Beta","status":"published","attributes":{"postcode_prefixes":["KF4"]}}],"next_cursor":""}`, nil
		}
		return `{"items":[{"name":"Alpha","status":"published","attributes":{"postcode_prefixes":[" kf 3 ","KF3",5]}},
 {"name":"Hidden","status":"draft","attributes":{"postcode_prefixes":["ZZ"]}}],"next_cursor":"c2"}`, nil
	}
	areas, err := loadAreas("kelford-areas")
	if err != nil {
		t.Fatal(err)
	}
	if len(areas) != 2 || areas[0].Title != "Alpha" || areas[1].Title != "Beta" ||
		len(areas[0].Prefixes) != 1 || areas[0].Prefixes[0] != "KF3" {
		t.Fatalf("areas = %+v", areas)
	}
	if len(h.entityCalls) != 2 || len(h.dbCalls()) != 0 {
		t.Errorf("%d reads, %d db calls", len(h.entityCalls), len(h.dbCalls()))
	}
}
