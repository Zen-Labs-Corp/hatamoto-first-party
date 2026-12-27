package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

// attendee is one named person of a booking. DOB is "2006-01-02". Names and
// dates of birth are never logged, audited, mailed or put on a public page.
type attendee struct {
	FirstName string `json:"first_name"`
	DOB       string `json:"dob"`
}

// savedAttendee is an attendee a customer saved for the next booking.
type savedAttendee struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	DOB       string `json:"dob"`
}

const (
	maxAttendeeName   = 40
	maxSavedAttendees = 20
	maxAttendeeYears  = 120

	dateLayout = "2006-01-02"
)

// savedAttendeesSQL: the customer's saved attendees, newest use first. $1 customer.
const savedAttendeesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'first_name', first_name, 'dob', dob) ORDER BY last_used_at DESC, id), '[]'::jsonb)
FROM (SELECT * FROM cb_saved_attendees WHERE customer_id = $1::bigint ORDER BY last_used_at DESC, id LIMIT 20) x`

// parseAttendees reads the attendee fields of a booking form: "attendee" (ids
// of the customer's saved attendees) and repeated "new_name"/"new_dob" pairs (a
// pair with both blank is skipped). saved is the customer's own list (loaded
// by the caller with savedAttendeesSQL, so an id of another customer is
// unknown). today is the local date used for "not in the future".
//
// ok is false (the caller answers 400) for an unknown id, a malformed or
// future date, a date more than 120 years back, a name without a date or the
// reverse, and a name that is too long or has control characters. A repeat
// (same lower-case name and date) or more than max attendees comes back as
// reason "attendees" with ok true and no list: the caller shows that step.
// No attendee means the customer themself (an empty list).
func parseAttendees(v url.Values, saved []savedAttendee, max int, today time.Time) (list []attendee, reason string, ok bool) {
	list = []attendee{}
	for _, raw := range v["attendee"] {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return nil, "", false
		}
		found := false
		for _, s := range saved {
			if s.ID == id {
				list = append(list, attendee{FirstName: s.FirstName, DOB: s.DOB})
				found = true
				break
			}
		}
		if !found {
			return nil, "", false
		}
	}
	names, dobs := v["new_name"], v["new_dob"]
	for i := 0; i < len(names) || i < len(dobs); i++ {
		var name, dob string
		if i < len(names) {
			name = strings.TrimSpace(names[i])
		}
		if i < len(dobs) {
			dob = strings.TrimSpace(dobs[i])
		}
		if name == "" && dob == "" {
			continue
		}
		if !validText(name, maxAttendeeName) || !validDOB(dob, today) {
			return nil, "", false
		}
		list = append(list, attendee{FirstName: name, DOB: dob})
	}
	seen := map[string]bool{}
	for _, a := range list {
		key := strings.ToLower(a.FirstName) + "\x00" + a.DOB
		if seen[key] {
			return nil, "attendees", true
		}
		seen[key] = true
	}
	if len(list) > max {
		return nil, "attendees", true
	}
	return list, "", true
}

// validDOB accepts a real date that is not after today and not more than 120
// years before it.
func validDOB(s string, today time.Time) bool {
	d, err := time.Parse(dateLayout, s)
	if err != nil {
		return false
	}
	t := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	return !d.After(t) && !d.Before(t.AddDate(-maxAttendeeYears, 0, 0))
}

// ageOn is the age in whole years on day, the rule of ruleAgeRefused
// (Postgres age(): a 29 Feb birthday turns a year older on 1 Mar in common years).
func ageOn(dob, day time.Time) int {
	years := day.Year() - dob.Year()
	if day.Month() < dob.Month() || (day.Month() == dob.Month() && day.Day() < dob.Day()) {
		years--
	}
	return years
}
