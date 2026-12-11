package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// Local time is computed here and nowhere else: a day is a calendar date in
// the site's time zone, a time of day is minutes from local midnight, and an
// instant is built with time.Date so a day with a clock change keeps its wall
// clock hours.

const dateLayout = "2006-01-02"

// parseClock reads "HH:MM", 00:00 to 24:00 in steps of 5 minutes, as minutes
// from midnight.
func parseClock(v string) (int, bool) {
	if len(v) != 5 || v[2] != ':' {
		return 0, false
	}
	for _, i := range []int{0, 1, 3, 4} {
		if v[i] < '0' || v[i] > '9' {
			return 0, false
		}
	}
	h, m := int(v[0]-'0')*10+int(v[1]-'0'), int(v[3]-'0')*10+int(v[4]-'0')
	min := h*60 + m
	if m > 59 || min > 1440 || min%5 != 0 {
		return 0, false
	}
	return min, true
}

// clockText is the "HH:MM" text of minutes from midnight.
func clockText(min int) string { return fmt.Sprintf("%02d:%02d", min/60, min%60) }

// parseDate reads YYYY-MM-DD, years 2000 to 2100.
func parseDate(v string) (time.Time, bool) {
	d, err := time.Parse(dateLayout, v)
	if err != nil || d.Year() < 2000 || d.Year() > 2100 {
		return time.Time{}, false
	}
	return d, true
}

// localInstant is the instant of min minutes after local midnight of day in
// loc; 24:00 is the next local midnight.
func localInstant(day time.Time, min int, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), min/60, min%60, 0, 0, loc)
}

// isoWeekday is Monday 1 to Sunday 7.
func isoWeekday(day time.Time) int {
	if w := int(day.Weekday()); w != 0 {
		return w
	}
	return 7
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }
