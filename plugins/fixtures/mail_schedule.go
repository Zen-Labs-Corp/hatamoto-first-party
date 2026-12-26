package main

import "time"

// mailDue is one result-link mail and when it becomes due.
type mailDue struct {
	Kind string
	Due  time.Time
}

// dueMails is the schedule for one match: the morning link at 08:00 local on
// match day (when on) and the second link a set time after the expected end.
func dueMails(kickoff time.Time, loc *time.Location, durationMin int, morning bool, afterHours int) []mailDue {
	var out []mailDue
	if morning {
		y, m, d := kickoff.In(loc).Date()
		out = append(out, mailDue{"morning", time.Date(y, m, d, 8, 0, 0, 0, loc)})
	}
	after := kickoff.Add(time.Duration(durationMin)*time.Minute + time.Duration(afterHours)*time.Hour)
	return append(out, mailDue{"after", after})
}

// mailsToQueue is the kinds to queue now: due, and the link not yet expired.
// A morning mail is dropped once the second one is due (a late first run must
// not send both).
func mailsToQueue(kickoff, now time.Time, loc *time.Location, durationMin int, morning bool, afterHours, linkDays int) []string {
	if !now.Before(linkExpiry(kickoff, loc, linkDays)) {
		return nil
	}
	var kinds []string
	afterDue := false
	for _, d := range dueMails(kickoff, loc, durationMin, morning, afterHours) {
		if d.Due.After(now) {
			continue
		}
		kinds = append(kinds, d.Kind)
		afterDue = afterDue || d.Kind == "after"
	}
	if afterDue && len(kinds) > 1 {
		kinds = []string{"after"}
	}
	return kinds
}
