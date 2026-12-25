package main

import (
	"fmt"
	"math"
	"time"
)

const (
	phaseOpen   = "open"
	phaseSoon   = "soon"
	phaseClosed = "closed"

	// noCloseEditDays is how long an edit link lives when the call has no closing date.
	noCloseEditDays = 180
)

// cfpPhase is the state of the call at now. Both dates unset means the call
// is not set up: closed.
func (s settings) cfpPhase(now time.Time) string {
	if s.CFPOpens.IsZero() && s.CFPCloses.IsZero() {
		return phaseClosed
	}
	if !s.CFPOpens.IsZero() && now.Before(s.CFPOpens) {
		return phaseSoon
	}
	if !s.CFPCloses.IsZero() && !now.Before(s.CFPCloses) {
		return phaseClosed
	}
	return phaseOpen
}

// statusLine is the visitor text for the call.
func (s settings) statusLine(now time.Time) string {
	loc := s.location()
	switch s.cfpPhase(now) {
	case phaseSoon:
		return "The call for proposals opens on " + callDayLabel(s.CFPOpens, now, loc) + "."
	case phaseOpen:
		if s.CFPCloses.IsZero() {
			return "The call for proposals is open"
		}
		left := s.CFPCloses.Sub(now)
		if left < 24*time.Hour {
			return "Call for proposals closes today at " + s.CFPCloses.In(loc).Format("15:04")
		}
		days := int(math.Ceil(left.Hours() / 24))
		if days == 1 {
			return "Call for proposals closes in 1 day"
		}
		return fmt.Sprintf("Call for proposals closes in %d days", days)
	}
	return "The call for proposals is closed."
}

// closeLabel is the closing day as "14 March", or "" when there is no close.
func (s settings) closeLabel() string {
	if s.CFPCloses.IsZero() {
		return ""
	}
	return s.CFPCloses.In(s.location()).Format("2 January")
}

// editExpiry is when an edit link minted at now stops working.
func (s settings) editExpiry(now time.Time) time.Time {
	if !s.CFPCloses.IsZero() {
		return s.CFPCloses
	}
	return now.AddDate(0, 0, noCloseEditDays)
}

// dayLabel is "2 January", with the year when it is not the current one.
func callDayLabel(t, now time.Time, loc *time.Location) string {
	t = t.In(loc)
	if t.Year() != now.In(loc).Year() {
		return t.Format("2 January 2006")
	}
	return t.Format("2 January")
}
