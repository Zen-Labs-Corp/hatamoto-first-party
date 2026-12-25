package main

import (
	"strings"
	"testing"
	"time"
)

func TestICSEscapeFoldDay(t *testing.T) {
	if got := escapeText("a,b;c\\d\r\ne"); got != `a\,b\;c\\d\ne` {
		t.Errorf("escapeText = %q", got)
	}
	long := strings.Repeat("é", 60) // 120 octets
	for i, part := range strings.Split(fold(long), "\r\n") {
		if len(part) > icsMaxOctets {
			t.Errorf("physical line %d has %d octets", i, len(part))
		}
		if i > 0 && !strings.HasPrefix(part, " ") {
			t.Errorf("continuation %d lacks the space", i)
		}
	}
	if got := strings.ReplaceAll(fold(long), "\r\n ", ""); got != long {
		t.Error("folding changed the text")
	}
	if icsDay("2030-03-05") != "20300305" || icsDay("nope") != "" {
		t.Error("icsDay")
	}
}

func TestWriteFeedICS(t *testing.T) {
	exp := time.Date(2030, 3, 9, 0, 0, 0, 0, time.UTC)
	out := writeFeedICS("Bookings", []feedEvent{
		{ID: 1, Resource: "hall", Name: "Hall", Date: "2030-03-05", State: "booked", Customer: "Priya, Shah"},
		{ID: 2, Resource: "hall", Name: "Hall", Date: "2030-03-06", State: "held", Customer: "Sam", Expires: &exp},
		{ID: 3, Resource: "lawn", Name: "Lawn", Date: "2030-03-07", State: "covered"},
		{ID: 4, Resource: "lawn", Name: "Lawn", Date: "2030-03-31", State: "closed"},
		{ID: 5, Resource: "x", Date: "bad", State: "closed"},
	}, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), time.UTC)
	for _, want := range []string{
		"BEGIN:VCALENDAR\r\n", "END:VCALENDAR\r\n", "DTSTART;VALUE=DATE:20300305\r\n", "DTEND;VALUE=DATE:20300306\r\n",
		"SUMMARY:Booked: Priya\\, Shah (Hall)\r\n", "SUMMARY:Held to 2030-03-08: Sam (Hall)\r\n",
		"SUMMARY:Blocked (Lawn)\r\n", "SUMMARY:Closed (Lawn)\r\n", "DTEND;VALUE=DATE:20300401\r\n", "UID:date-1@" + icsUIDDomain + "\r\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("feed lacks %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "BEGIN:VEVENT") != 4 {
		t.Errorf("events = %d, want 4 (bad date left out)", strings.Count(out, "BEGIN:VEVENT"))
	}
}
