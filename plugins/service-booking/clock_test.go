package main

import (
	"testing"
	"time"
)

func TestParseClock(t *testing.T) {
	good := map[string]int{"00:00": 0, "09:30": 570, "18:05": 1085, "24:00": 1440}
	for in, want := range good {
		if got, ok := parseClock(in); !ok || got != want {
			t.Errorf("parseClock(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "9:30", "09:03", "24:05", "25:00", "09:60", "09-30", "ab:cd", "09:30 "} {
		if _, ok := parseClock(in); ok {
			t.Errorf("parseClock(%q) accepted", in)
		}
	}
	if got := clockText(570); got != "09:30" {
		t.Errorf("clockText(570) = %q", got)
	}
	if got := clockText(1440); got != "24:00" {
		t.Errorf("clockText(1440) = %q", got)
	}
}

func TestParseDate(t *testing.T) {
	if d, ok := parseDate("2027-03-28"); !ok || d.Day() != 28 {
		t.Errorf("parseDate good = %v, %v", d, ok)
	}
	for _, in := range []string{"", "2027-3-28", "1999-01-01", "2101-01-01", "2027-02-30", "x"} {
		if _, ok := parseDate(in); ok {
			t.Errorf("parseDate(%q) accepted", in)
		}
	}
}

// Europe/Rome moves its clocks forward at 02:00 on 2027-03-28 and back at
// 03:00 on 2027-10-31.
func TestLocalInstantAcrossClockChanges(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	day, _ := parseDate("2027-03-28")
	cases := []struct {
		day  time.Time
		min  int
		want string
	}{
		{day, 3 * 60, "2027-03-28T01:00:00Z"},                       // 03:00 CEST, the first hour after the change
		{day, 0, "2027-03-27T23:00:00Z"},                            // midnight, still CET
		{day, 1440, "2027-03-28T22:00:00Z"},                         // 24:00 is the next local midnight, CEST
		{day, 9 * 60, "2027-03-28T07:00:00Z"},                       // 09:00 CEST
		{mustDate(t, "2027-03-27"), 9 * 60, "2027-03-27T08:00:00Z"}, // 09:00 CET
	}
	for _, c := range cases {
		if got := localInstant(c.day, c.min, rome).UTC().Format(time.RFC3339); got != c.want {
			t.Errorf("%s +%d min = %s, want %s", c.day.Format(dateLayout), c.min, got, c.want)
		}
	}
}

func mustDate(t *testing.T, v string) time.Time {
	t.Helper()
	d, ok := parseDate(v)
	if !ok {
		t.Fatalf("bad date %q", v)
	}
	return d
}

func TestIsoWeekday(t *testing.T) {
	for date, want := range map[string]int{"2027-01-04": 1, "2027-01-05": 2, "2027-01-09": 6, "2027-01-10": 7} {
		if got := isoWeekday(mustDate(t, date)); got != want {
			t.Errorf("isoWeekday(%s) = %d, want %d", date, got, want)
		}
	}
}
