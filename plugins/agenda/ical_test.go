package main

import (
	"strings"
	"testing"
	"time"
)

func londonRows(t *testing.T) ([]publicRow, *time.Location) {
	t.Helper()
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	return []publicRow{
		{EntryID: "id-1", Title: "Talk, with; comma", URL: "/s/talk", Day: "2026-06-04", StartMin: 630, EndMin: 660, Room: "Main", Kind: "session"},
		{EntryID: "id-2", Title: "Lunch", Day: "2026-06-04", StartMin: 720, EndMin: 780, Kind: "break", URL: "https://example.org/lunch"},
	}, loc
}

func TestFold(t *testing.T) {
	got := fold("SUMMARY:" + strings.Repeat("é", 60))
	for _, l := range strings.Split(got, "\r\n") {
		if len(l) > icsMaxOctets {
			t.Errorf("line of %d octets", len(l))
		}
	}
	if strings.ReplaceAll(got, "\r\n ", "") != "SUMMARY:"+strings.Repeat("é", 60) {
		t.Error("folding changed the content")
	}
}

func TestEscapeText(t *testing.T) {
	if got := escapeText("a;b,c\\d\r\ne"); got != `a\;b\,c\\d\ne` {
		t.Errorf("got %q", got)
	}
}

func TestCalendarCRLF(t *testing.T) {
	rows, loc := londonRows(t)
	out := writeCalendar(rows, loc, time.Unix(0, 0))
	if strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") || !strings.HasSuffix(out, "END:VCALENDAR\r\n") {
		t.Errorf("line ends: %q", out)
	}
}

func TestCalendarStableUID(t *testing.T) {
	rows, loc := londonRows(t)
	a := writeCalendar(rows, loc, time.Unix(0, 0))
	b := writeCalendar(rows, loc, time.Unix(1000, 0))
	if !strings.Contains(a, "UID:id-1@agenda.hatamoto\r\n") {
		t.Errorf("uid: %s", a)
	}
	uids := func(s string) (u []string) {
		for _, l := range strings.Split(s, "\r\n") {
			if strings.HasPrefix(l, "UID:") {
				u = append(u, l)
			}
		}
		return
	}
	if strings.Join(uids(a), "|") != strings.Join(uids(b), "|") {
		t.Error("UIDs change with the stamp")
	}
}

func TestCalendarUTCTimes(t *testing.T) {
	rows, loc := londonRows(t)
	out := writeCalendar(rows, loc, time.Unix(0, 0))
	for _, want := range []string{"DTSTART:20260604T093000Z\r\n", "DTEND:20260604T100000Z\r\n", `SUMMARY:Talk\, with\; comma`, "LOCATION:Main"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
}

func TestCalendarIncludesBreaks(t *testing.T) {
	rows, loc := londonRows(t)
	if out := writeCalendar(rows, loc, time.Unix(0, 0)); !strings.Contains(out, "SUMMARY:Lunch") || strings.Count(out, "BEGIN:VEVENT") != 2 {
		t.Errorf("break missing: %q", out)
	}
}

func TestCalendarRelativeURLOmitted(t *testing.T) {
	rows, loc := londonRows(t)
	out := writeCalendar(rows, loc, time.Unix(0, 0))
	if strings.Contains(out, "URL:/s/talk") || !strings.Contains(out, "URL:https://example.org/lunch") {
		t.Errorf("urls: %q", out)
	}
}
