package main

import (
	"strings"
	"testing"
	"time"
)

func icsLines(s string) []string { return strings.Split(strings.TrimSuffix(s, "\r\n"), "\r\n") }

func hasLine(s, want string) bool {
	for _, l := range icsLines(s) {
		if l == want {
			return true
		}
	}
	return false
}

func lineWithPrefix(s, prefix string) string {
	for _, l := range icsLines(s) {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	return ""
}

func TestEscapeText(t *testing.T) {
	for in, want := range map[string]string{
		`a;b,c`:      `a\;b\,c`,
		`back\slash`: `back\\slash`,
		"two\nlines": `two\nlines`,
		"cr\r\nlf":   `cr\nlf`,
		"cr\rgone":   "crgone",
	} {
		if got := escapeText(in); got != want {
			t.Errorf("escapeText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFoldKeepsUTF8AndLimit(t *testing.T) {
	line := "SUMMARY:" + strings.Repeat("Ünïted Rôvers ", 12)
	out := fold(line)
	for i, part := range strings.Split(out, "\r\n") {
		if len(part) > icsMaxOctets {
			t.Errorf("physical line %d has %d octets", i, len(part))
		}
		if i > 0 && !strings.HasPrefix(part, " ") {
			t.Errorf("continuation %d lacks the space", i)
		}
	}
	if got := strings.ReplaceAll(out, "\r\n ", ""); got != line {
		t.Errorf("unfolded %q != %q", got, line)
	}
	if fold("short") != "short" {
		t.Error("a short line changed")
	}
}

func feedRow() pubMatch {
	return pubMatch{
		EntityID: "9f1c", Slug: "home-fc-v-away-town-2026-12-12", State: "scheduled", Version: 1,
		Kickoff: time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC),
		Home:    pubSide{Name: "Home FC", TeamSlug: "first-team"}, Away: pubSide{Name: "Away Town"},
		VenueText: "Millfield, Lane 2", Competition: "County League 2", Round: 5,
	}
}

func TestWriteFeed(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	out := writeFeed("First team", []pubMatch{feedRow()}, stamp, 105*time.Minute)
	for _, want := range []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "X-WR-CALNAME:First team", "UID:9f1c@fixtures.hatamoto", "SEQUENCE:1",
		"DTSTAMP:20261201T080000Z", "DTSTART:20261212T140000Z", "DTEND:20261212T154500Z", "SUMMARY:Home FC v Away Town",
		`LOCATION:Millfield\, Lane 2`, "STATUS:CONFIRMED", `DESCRIPTION:County League 2\, Round 5`, "END:VEVENT", "END:VCALENDAR",
	} {
		if !hasLine(out, want) {
			t.Errorf("missing line %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "\n") && strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Error("a bare LF in the file")
	}
	if strings.Contains(out, "URL:") || strings.Contains(out, "TZID") {
		t.Error("the feed has a URL or a local time")
	}
}

func TestWriteFeedStatesAndScores(t *testing.T) {
	stamp := time.Now()
	for state, want := range map[string]string{"cancelled": "CANCELLED", "abandoned": "CANCELLED", "postponed": "TENTATIVE", "scheduled": "CONFIRMED", "played": "CONFIRMED"} {
		r := feedRow()
		r.State = state
		if out := writeFeed("x", []pubMatch{r}, stamp, time.Hour); !hasLine(out, "STATUS:"+want) {
			t.Errorf("%s: %s", state, lineWithPrefix(out, "STATUS"))
		}
	}
	r := feedRow()
	r.State, r.HomeScore, r.AwayScore = "played", ip(3), ip(1)
	if out := writeFeed("x", []pubMatch{r}, stamp, time.Hour); !hasLine(out, "SUMMARY:Home FC v Away Town (3-1)") {
		t.Errorf("played summary: %s", lineWithPrefix(out, "SUMMARY"))
	}
	r.EntityID = ""
	if out := writeFeed("x", []pubMatch{r}, stamp, time.Hour); strings.Contains(out, "VEVENT") {
		t.Error("a match without an entry has no stable UID and must not be written")
	}
	long := feedRow()
	long.Home.Name = strings.Repeat("Ünited ", 20)
	for _, l := range strings.Split(writeFeed("x", []pubMatch{long}, stamp, time.Hour), "\r\n") {
		if len(l) > icsMaxOctets {
			t.Errorf("line of %d octets", len(l))
		}
	}
}

// TestICSMoveKeepsUID: a move changes the time and the version, never the UID.
func TestICSMoveKeepsUID(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	before := feedRow()
	after := before
	after.Kickoff = time.Date(2026, 12, 13, 10, 30, 0, 0, time.UTC)
	after.Version = 2
	after.Slug = "home-fc-v-away-town-2026-12-13" // the slug follows the date at creation only; here it must not matter
	a := writeFeed("x", []pubMatch{before}, stamp, 105*time.Minute)
	b := writeFeed("x", []pubMatch{after}, stamp, 105*time.Minute)
	if lineWithPrefix(a, "UID:") != lineWithPrefix(b, "UID:") || lineWithPrefix(a, "UID:") != "UID:9f1c@fixtures.hatamoto" {
		t.Fatalf("UID changed: %q -> %q", lineWithPrefix(a, "UID:"), lineWithPrefix(b, "UID:"))
	}
	if lineWithPrefix(a, "SEQUENCE:") != "SEQUENCE:1" || lineWithPrefix(b, "SEQUENCE:") != "SEQUENCE:2" {
		t.Fatalf("SEQUENCE %q -> %q", lineWithPrefix(a, "SEQUENCE:"), lineWithPrefix(b, "SEQUENCE:"))
	}
	if lineWithPrefix(a, "DTSTART:") == lineWithPrefix(b, "DTSTART:") || lineWithPrefix(b, "DTSTART:") != "DTSTART:20261213T103000Z" {
		t.Fatalf("DTSTART %q -> %q", lineWithPrefix(a, "DTSTART:"), lineWithPrefix(b, "DTSTART:"))
	}
}

// TestPGICSMoveKeepsUID moves a match through the office's own update
// statement and reads it back through the public read model.
func TestPGICSMoveKeepsUID(t *testing.T) {
	p := newPGFixture(t, 3)
	k := time.Now().Add(72 * time.Hour).Truncate(time.Minute)
	id := p.match(0, 2, k, "scheduled")
	feed := func() string {
		rows, _, err := loadMatches(matchFilter{Mode: modeFixtures, Limit: 5})
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows %d, err %v", len(rows), err)
		}
		return writeFeed("x", rows, time.Now(), time.Hour)
	}
	a := feed()
	n, err := dbExecN(sqlMatchUpdate, id, p.l.season, p.l.comp, p.l.div, nil, p.l.sides[0], p.l.sides[2], timeArg(k.Add(20*time.Hour)), nil, nil, "Pitch 2", "scheduled", nil)
	if err != nil || n != 1 {
		t.Fatalf("update %d, %v", n, err)
	}
	b := feed()
	if lineWithPrefix(a, "UID:") != lineWithPrefix(b, "UID:") {
		t.Fatalf("UID %q -> %q", lineWithPrefix(a, "UID:"), lineWithPrefix(b, "UID:"))
	}
	if lineWithPrefix(a, "SEQUENCE:") != "SEQUENCE:1" || lineWithPrefix(b, "SEQUENCE:") != "SEQUENCE:2" {
		t.Fatalf("SEQUENCE %q -> %q", lineWithPrefix(a, "SEQUENCE:"), lineWithPrefix(b, "SEQUENCE:"))
	}
	if lineWithPrefix(a, "DTSTART:") == lineWithPrefix(b, "DTSTART:") {
		t.Fatal("DTSTART did not change")
	}
}
