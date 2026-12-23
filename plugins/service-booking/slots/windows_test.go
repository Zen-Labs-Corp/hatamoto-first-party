package slots

import (
	"testing"
	"time"
)

var morning, afternoon = Window{"8am to 12pm", 8 * 60, 12 * 60}, Window{"12pm to 4pm", 12 * 60, 16 * 60}

func TestInWindow(t *testing.T) {
	in := salon(cut)
	in.People = []Person{{ID: 1, Hours: everyDay(span(8*60, 17*60))}}
	all := Day(in, day)
	for _, tc := range []struct {
		name       string
		w          Window
		first, end string
	}{
		{"morning", morning, "08:00", "11:45"},
		{"afternoon", afternoon, "12:00", "15:45"},
		{"to midnight", Window{"late", 16 * 60, 1440}, "16:00", "16:00"},
	} {
		got := InWindow(all, tc.w, utc)
		if len(got) == 0 || hhmm(got[0].Start) != tc.first || hhmm(got[len(got)-1].Start) != tc.end {
			t.Errorf("%s: got %d slots", tc.name, len(got))
		}
	}
	if got := InWindow(all, Window{"none", 18 * 60, 1440}, utc); len(got) != 0 {
		t.Errorf("after hours: %d slots", len(got))
	}
}

func TestWindowOf(t *testing.T) {
	ws := []Window{morning, afternoon}
	for _, tc := range []struct {
		h, m, want int
	}{{7, 55, -1}, {8, 0, 0}, {11, 55, 0}, {12, 0, 1}, {15, 55, 1}, {16, 0, -1}} {
		if got := WindowOf(ws, at(tc.h, tc.m), utc); got != tc.want {
			t.Errorf("%02d:%02d = %d, want %d", tc.h, tc.m, got, tc.want)
		}
	}
}

func TestWindowBoundsDST(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	// Clocks go forward on 2027-03-28 at 01:00 UTC.
	d := time.Date(2027, 3, 28, 0, 0, 0, 0, time.UTC)
	s, e := morning.Bounds(d, london)
	if s.UTC().Format("15:04") != "07:00" || e.UTC().Format("15:04") != "11:00" {
		t.Errorf("DST day bounds = %v %v", s.UTC(), e.UTC())
	}
	if got := WindowOf([]Window{morning}, s, london); got != 0 {
		t.Errorf("WindowOf(start) = %d", got)
	}
	if got := WindowOf([]Window{morning}, e, london); got != -1 {
		t.Errorf("WindowOf(end) = %d, the end is outside", got)
	}
	// A winter day has no offset.
	s, _ = morning.Bounds(time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC), london)
	if s.UTC().Format("15:04") != "08:00" {
		t.Errorf("winter start = %v", s.UTC())
	}
	// 24:00 is the next local midnight; the day is 23 hours long here.
	s, e = Window{"late", 0, 1440}.Bounds(d, london)
	if e.Sub(s) != 23*time.Hour {
		t.Errorf("full DST day = %v, want 23h", e.Sub(s))
	}
	if !e.Equal(time.Date(2027, 3, 29, 0, 0, 0, 0, london)) {
		t.Errorf("24:00 = %v", e)
	}
}
