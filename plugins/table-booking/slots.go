package main

import (
	"fmt"
	"strconv"
	"time"
)

// cellLen is the length of one inventory cell. Claims and counters are kept
// per cell of fifteen minutes of real (UTC) time.
const cellLen = 15 * time.Minute

// civilDate is a calendar day in the venue's time zone.
type civilDate struct {
	Y int
	M time.Month
	D int
}

func (d civilDate) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Y, int(d.M), d.D) }

// key orders dates.
func (d civilDate) key() int { return d.Y*10000 + int(d.M)*100 + d.D }

// addDays moves by whole calendar days (never by 24 hours).
func (d civilDate) addDays(n int) civilDate {
	return dateOf(time.Date(d.Y, d.M, d.D, 12, 0, 0, 0, time.UTC).AddDate(0, 0, n))
}

// isoWeekday is 1 (Monday) to 7 (Sunday).
func (d civilDate) isoWeekday() int {
	w := int(time.Date(d.Y, d.M, d.D, 12, 0, 0, 0, time.UTC).Weekday())
	if w == 0 {
		return 7
	}
	return w
}

// dateOf is the calendar day t shows on its own clock.
func dateOf(t time.Time) civilDate {
	y, m, d := t.Date()
	return civilDate{y, m, d}
}

// parseDate reads YYYY-MM-DD and refuses anything else, such as 2027-02-30.
func parseDate(s string) (civilDate, bool) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil || len(s) != 10 {
		return civilDate{}, false
	}
	return dateOf(t), true
}

// today is the current day in the venue's time zone.
func today(loc *time.Location) civilDate { return dateOf(now().In(loc)) }

// service is the part of a setup service the engine plans with.
type service struct {
	ID          int64
	Name        string
	Weekdays    []int
	First, Last string // HH:MM local seating times
	Turn        [4]int // minutes for parties of 1-2, 3-4, 5-6, 7+
	Pace        int    // covers arriving per cell, 0 = no limit
	Mode        string // tables or covers
	CoversCap   *int   // covers mode: covers present per cell
	WalkinPct   *int   // nil = the walkin_default_pct setting
	ConfirmText string
}

// turnFor is how long a party keeps its table.
func turnFor(s service, party int) time.Duration {
	i := 3
	switch {
	case party <= 2:
		i = 0
	case party <= 4:
		i = 1
	case party <= 6:
		i = 2
	}
	return time.Duration(s.Turn[i]) * time.Minute
}

// minutes is the minute of the day of an HH:MM string.
func minutes(hhmm string) (int, bool) {
	if len(hhmm) != 5 || hhmm[2] != ':' {
		return 0, false
	}
	h, err1 := strconv.Atoi(hhmm[:2])
	m, err2 := strconv.Atoi(hhmm[3:])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// seatings lists the seating instants of a service on a day, first to last in
// steps of fifteen minutes of wall time. Each is built from the local wall
// clock, so 20:15 stays 20:15 across a clock change; a wall time that does not
// exist (the hour skipped in spring) is left out.
func seatings(s service, day civilDate, loc *time.Location) []time.Time {
	first, ok1 := minutes(s.First)
	last, ok2 := minutes(s.Last)
	if !ok1 || !ok2 {
		return nil
	}
	var out []time.Time
	for m := first; m <= last; m += 15 {
		t := time.Date(day.Y, day.M, day.D, m/60, m%60, 0, 0, loc)
		if t.Hour() != m/60 || t.Minute() != m%60 || dateOf(t) != day {
			continue // no such wall time on this day
		}
		out = append(out, t)
	}
	return out
}

// cells lists the fifteen minute cells (UTC instants) that overlap
// [start, start+dwell). The start is rounded down and the end up, so a cell
// can be claimed for slightly longer than needed, never for less.
func cells(start time.Time, dwell time.Duration) []time.Time {
	step := int64(cellLen / time.Second)
	from := start.Unix() - mod(start.Unix(), step)
	end := start.Add(dwell).Unix()
	var out []time.Time
	for c := from; c < end; c += step {
		out = append(out, time.Unix(c, 0).UTC())
	}
	return out
}

func mod(a, b int64) int64 {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

// bookable reports whether a guest may still book a start: the cut-off has
// not passed and the day is inside the booking window, both reckoned in the
// venue's time zone.
func bookable(start time.Time, s engineSettings) bool {
	if !start.Add(-time.Duration(s.CutoffMin) * time.Minute).After(now()) {
		return false
	}
	return dateOf(start.In(s.Loc)).key() <= today(s.Loc).addDays(s.WindowDays).key()
}
