package main

import (
	"fmt"
	"time"
)

// Ages of people on a membership. Pure, UTC, the moment is always an argument.

// adultAge is the age from which a person counts as an adult.
const adultAge = 18

// cutoffIn is the cut-off date of year; a day past the end of the month is its last day.
func cutoffIn(month, day, year int) time.Time {
	if last := utcDate(year, month+1, 0).Day(); day > last {
		day = last
	}
	return utcDate(year, month, day)
}

// seasonCutoff is the latest cut-off date (month/day, UTC) on or before at.
func seasonCutoff(month, day int, at time.Time) time.Time {
	at = at.UTC()
	today := utcDate(at.Year(), int(at.Month()), at.Day())
	c := cutoffIn(month, day, at.Year())
	if c.After(today) {
		c = cutoffIn(month, day, at.Year()-1)
	}
	return c
}

// ageOn is full years between dob and at; a 29 February birthday counts on 1 March in other years.
func ageOn(dob, at time.Time) int {
	dob, at = dob.UTC(), at.UTC()
	years := at.Year() - dob.Year()
	birthday := utcDate(at.Year(), int(dob.Month()), dob.Day())
	if utcDate(at.Year(), int(at.Month()), at.Day()).Before(birthday) {
		years--
	}
	return years
}

// ageGroupOf is the first group with MinAge <= age <= MaxAge, "" when none.
func ageGroupOf(groups []ageGroup, age int) string {
	for _, g := range groups {
		if g.MinAge <= age && age <= g.MaxAge {
			return g.Name
		}
	}
	return ""
}

// adult is age >= 18 on at (calendar date, not the cut-off).
func adult(dob, at time.Time) bool { return ageOn(dob, at) >= adultAge }

// eligibleAge reports whether a person born on dob may hold a tier with the
// given age limits: dob is required when a limit is set, and the age on the
// cut-off must be inside the limits.
func eligibleAge(minAge, maxAge *int, dob *time.Time, cutoff time.Time) (ok bool, reason string) {
	if minAge == nil && maxAge == nil {
		return true, ""
	}
	if dob == nil {
		return false, "date of birth required"
	}
	age := ageOn(*dob, cutoff)
	if minAge != nil && age < *minAge {
		return false, fmt.Sprintf("minimum age %d", *minAge)
	}
	if maxAge != nil && age > *maxAge {
		return false, fmt.Sprintf("maximum age %d", *maxAge)
	}
	return true, ""
}

// eligible reports whether a person born on dob may hold tier t on the cut-off date.
func eligible(t tier, dob *time.Time, cutoff time.Time) (ok bool, reason string) {
	return eligibleAge(t.MinAge, t.MaxAge, dob, cutoff)
}
