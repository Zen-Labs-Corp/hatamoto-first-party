package main

import "time"

// Renewal dates of tiers that renew on a fixed day of the year. Everything
// here is pure, works in UTC and takes the moment as an argument.

// renewalWindow is how close to the renewal date a new member joins for free:
// within it the first paid period starts on the date and runs a whole year.
const renewalWindow = 14 * 24 * time.Hour

// firstPeriod is how a new subscription on a dated tier starts.
type firstPeriod struct {
	Anchor time.Time // zero: no billing_cycle_anchor (joining on the renewal date)
	End    time.Time // the next renewal date after the first paid period
	Free   bool      // the days until Anchor are not charged (inside renewalWindow)
}

func utcDate(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// renewalAt decides how a subscription started at at begins on the yearly renewal date month/day.
func renewalAt(month, day int, at time.Time) firstPeriod {
	at = at.UTC()
	date := utcDate(at.Year(), month, day)
	if at.Year() == date.Year() && at.Month() == date.Month() && at.Day() == date.Day() {
		return firstPeriod{End: date.AddDate(1, 0, 0)}
	}
	next := date
	if !date.After(at) {
		next = date.AddDate(1, 0, 0)
	}
	if next.Sub(at) <= renewalWindow {
		return firstPeriod{Anchor: next, End: next.AddDate(1, 0, 0), Free: true}
	}
	return firstPeriod{Anchor: next, End: next}
}

// monthlyAnchor is the next billing day of a monthly plan that bills on day;
// zero when at is already that day of the month.
func monthlyAnchor(day int, at time.Time) time.Time {
	at = at.UTC()
	if at.Day() == day {
		return time.Time{}
	}
	m := utcDate(at.Year(), int(at.Month()), day)
	if !m.After(at) {
		m = utcDate(at.Year(), int(at.Month())+1, day)
	}
	return m
}

// instalmentCount is the payments of a monthly plan billed on day from at
// until end: one for the stub period before the first anchor (when there is
// one) plus the whole months from there to end.
func instalmentCount(day int, at, end time.Time) int {
	n := 0
	first := monthlyAnchor(day, at)
	if first.IsZero() {
		first = utcDate(at.UTC().Year(), int(at.UTC().Month()), day)
	} else {
		n++
	}
	for d := first; d.Before(end); d = utcDate(d.Year(), int(d.Month())+1, day) {
		n++
	}
	return n
}
