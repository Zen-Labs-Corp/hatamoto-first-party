package main

import (
	"regexp"
	"slices"
	"time"
)

// Limits of a schedule; the database checks (migrations/007_slots.sql) are the
// floor, these are the caps the editor keeps to.
const (
	maxSchedTimes  = 48
	maxClosedDates = 366
	maxNoticeHours = 720
	maxDecideHours = 720
	maxPartyCap    = 100
	defaultDecide  = 24 // hours before the start, when a minimum is set and none is given
)

var clockRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// schedTime is one time of day of a schedule; Weekdays narrows the schedule's
// own weekdays for this time (ISO, Monday 1).
type schedTime struct {
	At       string `json:"at"`
	Weekdays []int  `json:"weekdays,omitempty"`
}

// scheduleBody is a schedule as the owner edits it and as it is read back.
type scheduleBody struct {
	ID          int64       `json:"id"`
	Entry       string      `json:"entry"`
	StartsOn    string      `json:"starts_on"` // YYYY-MM-DD
	EndsOn      string      `json:"ends_on"`   // YYYY-MM-DD, empty = open
	Weekdays    []int       `json:"weekdays"`
	Times       []schedTime `json:"times"`
	Duration    int         `json:"duration_minutes"`
	Capacity    int         `json:"capacity"`
	Closed      []string    `json:"closed_dates"`
	TimeZone    string      `json:"time_zone"`
	Notice      int         `json:"notice_hours"`
	MinParty    int         `json:"min_party"`
	MaxParty    *int        `json:"max_party"`
	MinGuests   *int        `json:"min_guests"`
	DecideHours *int        `json:"decide_hours"`
}

// validWeekdays checks ISO weekdays and returns them sorted and without duplicates.
func validWeekdays(in []int) ([]int, bool) {
	out := slices.Clone(in)
	for _, d := range out {
		if d < 1 || d > 7 {
			return nil, false
		}
	}
	slices.Sort(out)
	return slices.Compact(out), true
}

// validSchedule checks the body, fills the defaults and cleans the lists in
// place. It returns "" when the schedule is fine, else a fixed message for the owner.
func validSchedule(b *scheduleBody) string {
	if !idOK(b.Entry) || b.ID < 0 {
		return "Pick an entry."
	}
	start, err := time.Parse(dateLayout, b.StartsOn)
	if err != nil {
		return "Give the first day as a date."
	}
	if b.EndsOn != "" {
		end, err := time.Parse(dateLayout, b.EndsOn)
		if err != nil {
			return "Give the last day as a date, or leave it empty."
		}
		if end.Before(start) {
			return "The last day is before the first day."
		}
	}
	if len(b.Weekdays) == 0 {
		return "Pick at least one weekday."
	}
	days, ok := validWeekdays(b.Weekdays)
	if !ok {
		return "Weekdays are 1 (Monday) to 7 (Sunday)."
	}
	b.Weekdays = days
	if len(b.Times) == 0 || len(b.Times) > maxSchedTimes {
		return "Give between 1 and 48 times of day."
	}
	seen := map[string]bool{}
	for i, t := range b.Times {
		if !clockRe.MatchString(t.At) {
			return "A time of day is written HH:MM, from 00:00 to 23:59."
		}
		if seen[t.At] {
			return "A time of day is listed twice."
		}
		seen[t.At] = true
		if t.Weekdays != nil {
			wd, ok := validWeekdays(t.Weekdays)
			if !ok || len(wd) == 0 {
				return "Weekdays of a time are 1 (Monday) to 7 (Sunday)."
			}
			b.Times[i].Weekdays = wd
		}
	}
	if b.Duration < 1 || b.Duration > 1440 {
		return "The length is between 1 minute and 24 hours."
	}
	if b.Capacity < 1 || b.Capacity > 100000 {
		return "The size is between 1 and 100000 places."
	}
	if len(b.Closed) > maxClosedDates {
		return "Too many closed days."
	}
	for _, d := range b.Closed {
		if _, err := time.Parse(dateLayout, d); err != nil {
			return "A closed day is not a date."
		}
	}
	if n := len(b.TimeZone); n < 1 || n > 64 || b.TimeZone == "Local" {
		return "Pick a time zone."
	}
	if _, err := time.LoadLocation(b.TimeZone); err != nil {
		return "Pick a time zone."
	}
	if b.Notice < 0 || b.Notice > maxNoticeHours {
		return "Notice is between 0 and 720 hours."
	}
	if b.MinParty < 0 {
		return "The smallest group is at least 1."
	}
	if b.MinParty == 0 {
		b.MinParty = 1
	}
	if b.MaxParty != nil && (*b.MaxParty < 1 || *b.MaxParty > maxPartyCap || *b.MaxParty < b.MinParty) {
		return "The largest group is between the smallest group and 100."
	}
	if b.MinGuests != nil && (*b.MinGuests < 1 || *b.MinGuests > b.Capacity) {
		return "The minimum is between 1 and the size."
	}
	if b.DecideHours != nil && (*b.DecideHours < 0 || *b.DecideHours > maxDecideHours) {
		return "Decision time is between 0 and 720 hours."
	}
	if b.MinGuests != nil && b.DecideHours == nil {
		d := defaultDecide
		b.DecideHours = &d
	}
	return ""
}

// fitsSchedule reports whether a time starting at t is one the schedule makes
// (the rule of materialiseSchedule): its local date lies in the season and is
// not closed, and one time of day matches on an allowed weekday.
func fitsSchedule(b scheduleBody, loc *time.Location, t time.Time) bool {
	local := t.In(loc)
	day := local.Format(dateLayout)
	if day < b.StartsOn || (b.EndsOn != "" && day > b.EndsOn) || slices.Contains(b.Closed, day) {
		return false
	}
	clock := local.Format("15:04")
	wd := int(local.Weekday())
	if wd == 0 {
		wd = 7
	}
	for _, st := range b.Times {
		if st.At != clock {
			continue
		}
		days := b.Weekdays
		if st.Weekdays != nil {
			days = st.Weekdays
		}
		if slices.Contains(days, wd) {
			return true
		}
	}
	return false
}

// timeLabel is a time as the owner reads it: "Thu 10 Apr 2027, 18:00" in its zone.
func timeLabel(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("Mon 2 Jan 2006, 15:04")
}
