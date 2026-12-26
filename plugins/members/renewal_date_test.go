package main

import (
	"testing"
	"time"
)

func utc(y, m, d, h int) time.Time { return time.Date(y, time.Month(m), d, h, 0, 0, 0, time.UTC) }

func TestRenewalAt(t *testing.T) {
	for _, c := range []struct {
		name       string
		month, day int
		at         time.Time
		want       firstPeriod
	}{
		{"months ahead", 9, 1, utc(2026, 12, 7, 10), firstPeriod{Anchor: utc(2027, 9, 1, 0), End: utc(2027, 9, 1, 0)}},
		{"inside the window", 9, 1, utc(2027, 8, 20, 0), firstPeriod{Anchor: utc(2027, 9, 1, 0), End: utc(2028, 9, 1, 0), Free: true}},
		{"14 days and 6 hours before", 9, 1, utc(2027, 8, 17, 18), firstPeriod{Anchor: utc(2027, 9, 1, 0), End: utc(2027, 9, 1, 0)}},
		{"exactly 14 days", 9, 1, utc(2027, 8, 18, 0), firstPeriod{Anchor: utc(2027, 9, 1, 0), End: utc(2028, 9, 1, 0), Free: true}},
		{"on the day", 9, 1, utc(2027, 9, 1, 15), firstPeriod{End: utc(2028, 9, 1, 0)}},
		{"the day after", 9, 1, utc(2027, 9, 2, 0), firstPeriod{Anchor: utc(2028, 9, 1, 0), End: utc(2028, 9, 1, 0)}},
		{"year end into a January date", 1, 1, utc(2026, 12, 31, 9), firstPeriod{Anchor: utc(2027, 1, 1, 0), End: utc(2028, 1, 1, 0), Free: true}},
	} {
		if got := renewalAt(c.month, c.day, c.at); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestMonthlyAnchor(t *testing.T) {
	for _, c := range []struct {
		name string
		day  int
		at   time.Time
		want time.Time
	}{
		{"next month, across the year", 1, utc(2026, 12, 7, 10), utc(2027, 1, 1, 0)},
		{"later this month", 15, utc(2026, 12, 7, 10), utc(2026, 12, 15, 0)},
		{"on the day", 1, utc(2026, 12, 1, 10), time.Time{}},
	} {
		if got := monthlyAnchor(c.day, c.at); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestInstalmentCount(t *testing.T) {
	end := utc(2027, 9, 1, 0)
	if got := instalmentCount(1, utc(2026, 12, 7, 10), end); got != 9 {
		t.Errorf("with a stub: %d, want 9", got)
	}
	if got := instalmentCount(1, utc(2026, 12, 1, 10), end); got != 9 {
		t.Errorf("on the day: %d, want 9", got)
	}
	if got := instalmentCount(1, utc(2027, 8, 20, 0), end); got != 1 {
		t.Errorf("last stub: %d, want 1", got)
	}
}
