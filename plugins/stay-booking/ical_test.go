package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func icalDay(t *testing.T, loc *time.Location, s string) time.Time {
	t.Helper()
	d, err := time.ParseInLocation(dateLayout, s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// checkICS is a strict structural check of a generated calendar.
func checkICS(t *testing.T, body string) {
	t.Helper()
	if !strings.HasSuffix(body, "\r\n") {
		t.Fatal("body does not end with CRLF")
	}
	if strings.Contains(strings.ReplaceAll(body, "\r\n", ""), "\n") {
		t.Fatal("bare LF")
	}
	lines := strings.Split(strings.TrimSuffix(body, "\r\n"), "\r\n")
	var stack []string
	var ev map[string]string
	var hasVersion, hasProd bool
	for _, l := range lines {
		if len(l) > icsMaxOctets {
			t.Fatalf("line of %d octets: %q", len(l), l)
		}
	}
	for _, l := range strings.Split(unfold(body), "\r\n") {
		if l == "" {
			continue
		}
		name, val, _ := strings.Cut(l, ":")
		switch name {
		case "BEGIN":
			stack = append(stack, val)
			if val == "VEVENT" {
				ev = map[string]string{}
			}
		case "END":
			if len(stack) == 0 || stack[len(stack)-1] != val {
				t.Fatalf("END:%s does not match %v", val, stack)
			}
			stack = stack[:len(stack)-1]
			if val == "VEVENT" {
				for _, k := range []string{"UID", "DTSTAMP", "DTSTART;VALUE=DATE", "DTEND;VALUE=DATE"} {
					if ev[k] == "" {
						t.Fatalf("VEVENT without %s", k)
					}
				}
				if ev["DTEND;VALUE=DATE"] <= ev["DTSTART;VALUE=DATE"] {
					t.Fatalf("DTEND %s not after DTSTART %s", ev["DTEND;VALUE=DATE"], ev["DTSTART;VALUE=DATE"])
				}
				ev = nil
			}
		default:
			if ev != nil {
				ev[name] = val
			}
			hasVersion = hasVersion || l == "VERSION:2.0"
			hasProd = hasProd || l == "PRODID:"+icsProdID
		}
	}
	if len(stack) != 0 {
		t.Fatalf("unclosed %v", stack)
	}
	if !strings.HasPrefix(body, "BEGIN:VCALENDAR\r\n") || !strings.HasSuffix(body, "END:VCALENDAR\r\n") {
		t.Fatal("not wrapped in VCALENDAR")
	}
	if !hasVersion || !hasProd {
		t.Fatal("missing VERSION or PRODID")
	}
}

func TestICalParseBookingSample(t *testing.T) {
	raw, err := os.ReadFile("testdata/booking.ics")
	if err != nil {
		t.Fatal(err)
	}
	loc := time.UTC
	got, err := parseICalStays(string(raw), loc, "1970-01-01")
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		in, out string
		cancel  bool
	}
	wants := map[string]want{
		"bk-1001@example.test": {"2027-03-14", "2027-03-16", false},
		"bk-1002@example.test": {"2027-03-16", "2027-03-18", false},
		"bk-0900@example.test": {"2026-12-01", "2026-12-03", false},
		"bk-1003@example.test": {"2027-03-20", "2027-03-22", true},
	}
	if len(got) != len(wants) {
		t.Fatalf("got %d stays, want %d: %+v", len(got), len(wants), got)
	}
	byUID := map[string]icalStay{}
	for _, s := range got {
		byUID[s.UID] = s
	}
	for uid, w := range wants {
		s, ok := byUID[uid]
		if !ok {
			t.Fatalf("%s missing", uid)
		}
		if !s.CheckIn.Equal(icalDay(t, loc, w.in)) || !s.CheckOut.Equal(icalDay(t, loc, w.out)) || s.Cancelled != w.cancel {
			t.Errorf("%s = %v..%v cancelled=%v", uid, s.CheckIn, s.CheckOut, s.Cancelled)
		}
		if s.nights() != 2 {
			t.Errorf("%s has %d nights", uid, s.nights())
		}
	}
	a, b := byUID["bk-1001@example.test"], byUID["bk-1002@example.test"]
	if a.CheckOut.After(b.CheckIn) {
		t.Error("back-to-back events overlap")
	}
	if want := "CLOSED - Not available - this room is reserved through the partner channel"; a.Summary != want {
		t.Errorf("folded summary = %q", a.Summary)
	}
}

func TestICalParseAirbnbSample(t *testing.T) {
	raw, err := os.ReadFile("testdata/airbnb.ics")
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseICalStays(string(raw), loc, "1970-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d stays: %+v", len(got), got)
	}
	if s := got[0]; s.UID != "air-2001@example.test" || !s.CheckIn.Equal(icalDay(t, loc, "2027-03-20")) ||
		!s.CheckOut.Equal(icalDay(t, loc, "2027-03-22")) || s.nights() != 2 {
		t.Errorf("UTC event = %+v", s)
	}
	if s := got[1]; s.UID != "air-2002@example.test" || !s.CheckIn.Equal(icalDay(t, loc, "2027-04-01")) ||
		!s.CheckOut.Equal(icalDay(t, loc, "2027-04-04")) || s.nights() != 3 {
		t.Errorf("TZID event = %+v", s)
	}
	// A UTC time late in the evening is the next day in the hotel zone.
	late := "BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:x\nDTSTART:20270320T233000Z\nDTEND:20270322T100000Z\nEND:VEVENT\nEND:VCALENDAR\n"
	got, _ = parseICalStays(late, loc, "1970-01-01")
	if len(got) != 1 || !got[0].CheckIn.Equal(icalDay(t, loc, "2027-03-21")) {
		t.Errorf("late UTC event = %+v", got)
	}
}

func TestICalParseSkipsAndErrors(t *testing.T) {
	if _, err := parseICalStays("<html>nope</html>", time.UTC, "1970-01-01"); err == nil {
		t.Fatal("expected error without VCALENDAR")
	}
	body := strings.Join([]string{
		"BEGIN:VCALENDAR",
		"BEGIN:VEVENT", "DTSTART;VALUE=DATE:20270301", "DTEND;VALUE=DATE:20270302", "END:VEVENT", // no UID
		"BEGIN:VEVENT", "UID:a", "DTSTART;VALUE=DATE:20270301", "DTEND;VALUE=DATE:20270301", "END:VEVENT", // zero nights
		"BEGIN:VEVENT", "UID:b", "RECURRENCE-ID;VALUE=DATE:20270301", "DTSTART;VALUE=DATE:20270301", "DTEND;VALUE=DATE:20270303", "END:VEVENT",
		"BEGIN:VEVENT", "UID:c", "DTSTART;VALUE=DATE:20270301", "END:VEVENT", // all-day without end: one night
		"BEGIN:VEVENT", "UID:d", "DTSTART:20270301T100000Z", "END:VEVENT", // datetime without end
		"END:VCALENDAR",
	}, "\r\n")
	got, err := parseICalStays(body, time.UTC, "1970-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].UID != "c" || got[0].nights() != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestICalWriteRoundTrip(t *testing.T) {
	loc := time.UTC
	ranges := []nightRange{
		{icalDay(t, loc, "2027-03-14"), icalDay(t, loc, "2027-03-16")},
		{icalDay(t, loc, "2027-03-20"), icalDay(t, loc, "2027-03-21")},
	}
	body := writeNightsCalendar("courtyard", ranges, now())
	checkICS(t, body)
	if !strings.Contains(body, "UID:courtyard-20270314@"+icsUIDDomain+"\r\n") || !strings.Contains(body, "SUMMARY:Reserved\r\n") {
		t.Fatalf("unexpected body:\n%s", body)
	}
	got, err := parseICalStays(body, loc, "1970-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(ranges) {
		t.Fatalf("round trip gave %d stays", len(got))
	}
	for i, r := range ranges {
		if !got[i].CheckIn.Equal(r.First) || !got[i].CheckOut.Equal(r.End) {
			t.Errorf("range %d: %v..%v, want %v..%v", i, got[i].CheckIn, got[i].CheckOut, r.First, r.End)
		}
	}
	checkICS(t, writeNightsCalendar("courtyard", nil, now()))
}

func TestICalCheckerOnBookingFile(t *testing.T) {
	// The strict checker also accepts the flow's per-booking file.
	body := writeStayICS(icsBooking(), icsHotel(), "Double", now())
	checkICS(t, body)
}
