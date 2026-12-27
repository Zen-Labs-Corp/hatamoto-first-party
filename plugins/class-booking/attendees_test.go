package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

var attendeesToday = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

var attendeesSaved = []savedAttendee{{ID: 7, FirstName: "Ada", DOB: "2014-05-01"}}

func TestParseAttendees(t *testing.T) {
	form := func(kv ...string) url.Values {
		v := url.Values{}
		for i := 0; i < len(kv); i += 2 {
			v.Add(kv[i], kv[i+1])
		}
		return v
	}
	list, reason, ok := parseAttendees(form("attendee", "7", "new_name", " Leo ", "new_dob", "2016-03-15"), attendeesSaved, 4, attendeesToday)
	if !ok || reason != "" || len(list) != 2 || list[0] != (attendee{"Ada", "2014-05-01"}) || list[1] != (attendee{"Leo", "2016-03-15"}) {
		t.Errorf("valid: %v %q %v", list, reason, ok)
	}
	if list, reason, ok := parseAttendees(url.Values{}, nil, 4, attendeesToday); !ok || reason != "" || list == nil || len(list) != 0 {
		t.Errorf("empty form: %v %q %v, want an empty list", list, reason, ok)
	}
	if list, _, ok := parseAttendees(form("new_name", "", "new_dob", ""), nil, 4, attendeesToday); !ok || len(list) != 0 {
		t.Errorf("blank pair: %v %v, want it skipped", list, ok)
	}
	for name, v := range map[string]url.Values{
		"unknown id":      form("attendee", "8"),
		"id not a number": form("attendee", "x"),
		"future":          form("new_name", "A", "new_dob", "2030-01-01"),
		"impossible day":  form("new_name", "A", "new_dob", "2015-02-30"),
		"wrong format":    form("new_name", "A", "new_dob", "15/03/2015"),
		"name no date":    form("new_name", "A", "new_dob", ""),
		"date no name":    form("new_name", "", "new_dob", "2015-03-15"),
		"name too long":   form("new_name", strings.Repeat("é", 41), "new_dob", "2015-03-15"),
		"control chars":   form("new_name", "A\x07b", "new_dob", "2015-03-15"),
		"too old":         form("new_name", "A", "new_dob", "1906-12-26"),
	} {
		if _, _, ok := parseAttendees(v, attendeesSaved, 4, attendeesToday); ok {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, ok := parseAttendees(form("new_name", strings.Repeat("é", 40), "new_dob", "1906-12-27"), nil, 4, attendeesToday); !ok {
		t.Error("a 40-rune name born exactly 120 years ago was refused")
	}
	if _, _, ok := parseAttendees(form("new_name", "A", "new_dob", "2026-12-27"), nil, 4, attendeesToday); !ok {
		t.Error("born today was refused")
	}
	if _, reason, ok := parseAttendees(form("attendee", "7", "new_name", "ADA", "new_dob", "2014-05-01"), attendeesSaved, 4, attendeesToday); !ok || reason != "attendees" {
		t.Errorf("repeat: %q %v, want reason attendees", reason, ok)
	}
	if _, reason, ok := parseAttendees(form("new_name", "A", "new_dob", "2015-01-01", "new_name", "B", "new_dob", "2015-01-01"), nil, 1, attendeesToday); !ok || reason != "attendees" {
		t.Errorf("over max: %q %v, want reason attendees", reason, ok)
	}
	if list, reason, ok := parseAttendees(form("new_name", "A", "new_dob", "2015-01-01", "new_name", "B", "new_dob", "2015-01-01"), nil, 2, attendeesToday); !ok || reason != "" || len(list) != 2 {
		t.Errorf("same date, two names: %v %q %v", list, reason, ok)
	}
}

func TestAgeOn(t *testing.T) {
	d := func(s string) time.Time {
		v, err := time.Parse(dateLayout, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		dob, day string
		want     int
	}{
		{"2015-03-15", "2026-03-15", 11}, // birthday on the day
		{"2015-03-15", "2026-03-14", 10}, // the day before
		{"2015-03-15", "2015-03-15", 0},
		{"2016-02-29", "2027-02-28", 10}, // common year: not yet on 28 Feb
		{"2016-02-29", "2027-03-01", 11}, // and a year older on 1 Mar
		{"2016-02-29", "2028-02-29", 12},
		{"2015-12-31", "2026-01-01", 10},
	} {
		if got := ageOn(d(c.dob), d(c.day)); got != c.want {
			t.Errorf("ageOn(%s, %s) = %d, want %d", c.dob, c.day, got, c.want)
		}
	}
}
