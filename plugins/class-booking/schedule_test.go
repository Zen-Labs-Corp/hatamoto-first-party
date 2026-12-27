package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func ptr(s string) *string { return &s }

func TestParseScheduleQuery(t *testing.T) {
	loc := berlin(t)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, loc) // Thursday
	cases := []struct {
		name string
		q    map[string]string
		want scheduleQuery
	}{
		{"defaults", nil, scheduleQuery{}},
		{"week 1", map[string]string{"week": "1"}, scheduleQuery{Week: 1}},
		{"week negative", map[string]string{"week": "-1"}, scheduleQuery{}},
		{"week too far", map[string]string{"week": "99"}, scheduleQuery{}},
		{"last week", map[string]string{"week": "2"}, scheduleQuery{Week: 2}},
		{"week past the sessions", map[string]string{"week": "3"}, scheduleQuery{}},
		{"day past the sessions", map[string]string{"day": "2026-12-31"}, scheduleQuery{}},
		{"week garbage", map[string]string{"week": "x"}, scheduleQuery{}},
		{"day past", map[string]string{"day": "2026-12-09"}, scheduleQuery{}},
		{"day in window", map[string]string{"day": "2026-12-12"}, scheduleQuery{Day: "2026-12-12"}},
		{"day next week", map[string]string{"day": "2026-12-17"}, scheduleQuery{Day: "2026-12-17", Week: 1}},
		{"day beyond the weeks", map[string]string{"day": "2028-01-01"}, scheduleQuery{}},
		{"day garbage", map[string]string{"day": "<b>"}, scheduleQuery{}},
		{"day wins over week", map[string]string{"day": "2026-12-12", "week": "3"}, scheduleQuery{Day: "2026-12-12"}},
		{"class ok", map[string]string{"class": "abc-1"}, scheduleQuery{Class: "abc-1"}},
		{"class path", map[string]string{"class": "../x"}, scheduleQuery{}},
		{"class long", map[string]string{"class": strings.Repeat("a", 65)}, scheduleQuery{}},
		{"instructor ok", map[string]string{"instructor": "i_9"}, scheduleQuery{Instructor: "i_9"}},
		{"time ok", map[string]string{"time": "evening"}, scheduleQuery{Time: "evening"}},
		{"time night", map[string]string{"time": "night"}, scheduleQuery{}},
	}
	for _, c := range cases {
		if got := parseScheduleQuery(c.q, today, 2); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestWindowDST(t *testing.T) {
	loc := berlin(t)
	today := time.Date(2027, 3, 25, 0, 0, 0, 0, loc)
	start := windowStart(today, 0)
	end := start.AddDate(0, 0, 7)
	if end.Format(dayLayout) != "2027-04-01" || end.Hour() != 0 {
		t.Errorf("window ends %s, want 2027-04-01 00:00 local", end)
	}
	if got := end.Sub(start); got != 167*time.Hour {
		t.Errorf("window is %s long across the clock change, want 167h", got)
	}
	if next := windowStart(today, 1); next.Format(dayLayout) != "2027-04-01" {
		t.Errorf("week 1 starts %s", next)
	}
}

func testSettings(t *testing.T) settings {
	t.Helper()
	s := defaultSettings()
	s.Loc = berlin(t)
	s.BookingOpensDays = 14
	return s
}

// TestRowModelNoBooking: a class that is not booked online lists with its
// time, place and coach and no spaces, link or waitlist.
func TestRowModelNoBooking(t *testing.T) {
	s := testSettings(t)
	nowT := time.Date(2026, 12, 10, 12, 0, 0, 0, s.Loc)
	start := time.Date(2026, 12, 11, 7, 0, 0, 0, s.Loc)
	for _, left := range []int{3, 0} {
		r := sessionRow{ID: 7, ClassID: "c1", ClassName: "Open session", InstructorName: "Maya", RoomName: "Studio 1",
			StartsAt: start, EndsAt: start.Add(time.Hour), Status: "scheduled", SpacesLeft: left, Booking: "none"}
		got := rowContent(r, s, nowT)
		if got["spaces"] != "" || got["action_href"] != "" || got["action_label"] != "" || got["note"] != "No booking needed" || got["cls"] != "cb-row" {
			t.Errorf("%d left: %v", left, got)
		}
		if got["name"] != "Open session" || got["time"] != "07:00" || got["meta"] != "60 min · Maya · Studio 1" {
			t.Errorf("%d left: time, place and coach are missing: %v", left, got)
		}
	}
	r := sessionRow{ID: 7, ClassName: "Open session", StartsAt: start, EndsAt: start.Add(time.Hour), Status: "cancelled", Booking: "none"}
	if got := rowContent(r, s, nowT); got["spaces"] != "Cancelled" {
		t.Errorf("a cancelled class still says so: %v", got)
	}
}

func TestRowModel(t *testing.T) {
	s := testSettings(t)
	nowT := time.Date(2026, 12, 10, 12, 0, 0, 0, s.Loc)
	mk := func(startsAt time.Time, status string, left int) sessionRow {
		return sessionRow{ID: 7, ClassID: "c1", ClassName: "Reformer", InstructorName: "Maya", RoomName: "Studio 1",
			StartsAt: startsAt, EndsAt: startsAt.Add(50 * time.Minute), Status: status, SpacesLeft: left}
	}
	tomorrow := time.Date(2026, 12, 11, 7, 0, 0, 0, s.Loc)
	cases := []struct {
		name                                 string
		row                                  sessionRow
		spaces, cls, href, label, notePrefix string
	}{
		{"open", mk(tomorrow, "scheduled", 3), "3 left", "cb-row", "/book?session=7", "Book", ""},
		{"full", mk(tomorrow, "scheduled", 0), "Full", "cb-row is-full is-waitlist", "/book?session=7&step=waitlist", "Waitlist", ""},
		{"cancelled", mk(tomorrow, "cancelled", 3), "Cancelled", "cb-row is-cancelled", "", "", ""},
		{"started", mk(nowT.Add(-time.Hour), "scheduled", 3), "", "cb-row", "", "", ""},
		{"not open yet", mk(time.Date(2026, 12, 24, 7, 0, 0, 0, s.Loc), "scheduled", 3), "3 left", "cb-row", "", "", "Booking opens Fri 11 Dec"},
	}
	for _, c := range cases {
		got := rowContent(c.row, s, nowT)
		if got["spaces"] != c.spaces || got["cls"] != c.cls || got["action_href"] != c.href || got["action_label"] != c.label {
			t.Errorf("%s: got %v", c.name, got)
		}
		if note, _ := got["note"].(string); note != c.notePrefix {
			t.Errorf("%s: note %q, want %q", c.name, note, c.notePrefix)
		}
	}
	got := rowContent(mk(tomorrow, "scheduled", 3), s, nowT)
	if got["time"] != "07:00" || got["datetime"] != "2026-12-11T07:00:00+01:00" || got["meta"] != "50 min · Maya · Studio 1" {
		t.Errorf("row fields: %v", got)
	}
	if got := rowContent(mk(tomorrow, "scheduled", 0), s, nowT); got["spaces_cls"] != "cb-spaces cb-full" {
		t.Errorf("full spaces_cls %v", got["spaces_cls"])
	}
}

// windowFixture is three sessions on Thu 10 Dec 2026 and one on Fri.
func windowFixture(loc *time.Location) []sessionRow {
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, loc) }
	row := func(id int64, class, cname string, inst *string, iname string, start time.Time) sessionRow {
		return sessionRow{ID: id, ClassID: class, ClassName: cname, InstructorID: inst, InstructorName: iname,
			RoomName: "Studio 1", StartsAt: start, EndsAt: start.Add(time.Hour), Status: "scheduled", SpacesLeft: 4}
	}
	return []sessionRow{
		row(1, "c1", "Reformer", ptr("i1"), "Maya", at(10, 7)),
		row(2, "c2", "Mat", ptr("i2"), "Jon", at(10, 13)),
		row(3, "c1", "Reformer", ptr("i1"), "Maya", at(10, 18)),
		row(4, "c3", "Barre", nil, "", at(11, 9)),
	}
}

func TestFilterRows(t *testing.T) {
	s := testSettings(t)
	rows := windowFixture(s.Loc)
	ids := func(rs []sessionRow) []int64 {
		var out []int64
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	cases := []struct {
		q    scheduleQuery
		want []int64
	}{
		{scheduleQuery{}, []int64{1, 2, 3, 4}},
		{scheduleQuery{Class: "c1"}, []int64{1, 3}},
		{scheduleQuery{Instructor: "i2"}, []int64{2}},
		{scheduleQuery{Time: "morning"}, []int64{1, 4}},
		{scheduleQuery{Time: "midday"}, []int64{2}},
		{scheduleQuery{Time: "evening"}, []int64{3}},
		{scheduleQuery{Class: "c1", Time: "evening"}, []int64{3}},
		{scheduleQuery{Class: "nope"}, nil},
	}
	for _, c := range cases {
		if got := ids(filterRows(rows, c.q, s.Loc)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v: got %v, want %v", c.q, got, c.want)
		}
	}

	// The options come from the unfiltered window, so a filter never empties them.
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, s.Loc)
	nowT := today.Add(6 * time.Hour)
	c := buildSchedule(rows, scheduleQuery{Class: "c2"}, s, s.lastWeek(), today, nowT)
	opts := c["class_opts"].([]option)
	var labels []string
	for _, o := range opts {
		labels = append(labels, o.Label)
	}
	if !reflect.DeepEqual(labels, []string{"All", "Barre", "Mat", "Reformer"}) {
		t.Errorf("class options %v", labels)
	}
	if !opts[2].Sel || opts[1].Sel || opts[0].Sel {
		t.Errorf("selected option wrong: %+v", opts)
	}
	if n := len(c["instructor_opts"].([]option)); n != 3 {
		t.Errorf("instructor options: %d, want All + 2", n)
	}
	days := c["days"].([]map[string]any)
	if len(days) != 7 {
		t.Fatalf("days: %d, want 7", len(days))
	}
	if n := len(days[0]["rows"].([]map[string]any)); n != 1 {
		t.Errorf("Thursday rows after the class filter: %d, want 1", n)
	}
	if days[0]["heading"] != "Thursday 10 December" {
		t.Errorf("heading %v", days[0]["heading"])
	}
	if c["reset_href"] != nil {
		t.Error("reset offered although rows match")
	}
	empty := buildSchedule(rows, scheduleQuery{Class: "zzz"}, s, s.lastWeek(), today, nowT)
	if empty["reset_href"] != "/schedule" || empty["empty"] == nil {
		t.Errorf("empty state missing: %v", empty["empty"])
	}
}

func TestBuildScheduleDayAndWeek(t *testing.T) {
	s := testSettings(t)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, s.Loc)
	nowT := today.Add(6 * time.Hour)
	c := buildSchedule(windowFixture(s.Loc), scheduleQuery{Day: "2026-12-11", Time: "morning"}, s, s.lastWeek(), today, nowT)
	days := c["days"].([]map[string]any)
	if len(days) != 1 || days[0]["date"] != "2026-12-11" {
		t.Fatalf("day view: %v", days)
	}
	tabs := c["tabs"].([]map[string]any)
	if len(tabs) != 7 || tabs[1]["on"] != true || tabs[0]["on"] != false {
		t.Errorf("tabs: %v", tabs)
	}
	if tabs[1]["href"] != "/schedule?day=2026-12-11&time=morning" {
		t.Errorf("tab href %v", tabs[1]["href"])
	}
	if c["all_href"] != "/schedule?time=morning" || c["prev_href"] != nil || c["next_href"] != "/schedule?time=morning&week=1" {
		t.Errorf("links: all %v prev %v next %v", c["all_href"], c["prev_href"], c["next_href"])
	}
	last := buildSchedule(nil, scheduleQuery{Week: s.lastWeek()}, s, s.lastWeek(), today, nowT)
	if s.lastWeek() != 2 || last["next_href"] != nil || last["prev_href"] != "/schedule?week=1" {
		t.Errorf("last week links: %v %v", last["prev_href"], last["next_href"])
	}
}

func TestLoadWindowOneQuery(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"latest":null,"rows":[{"id":1,"class_id":"c1","class_name":"Reformer","instructor_id":null,"instructor_name":"","room_name":"Studio 1",` +
			`"starts_at":"2026-12-10T06:00:00+00:00","ends_at":"2026-12-10T07:00:00+00:00","status":"scheduled","spaces_left":4}]}`, nil
	}
	loc := berlin(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, loc)
	rows, latest, err := loadWindow(from, from.AddDate(0, 0, 7))
	if err != nil || latest != nil || len(rows) != 1 || rows[0].SpacesLeft != 4 || rows[0].InstructorID != nil {
		t.Fatalf("rows %+v err %v", rows, err)
	}
	if len(h.calls) != 1 || h.calls[0].fn != sdk.FnDBQuery {
		t.Fatalf("calls: %+v", h.calls)
	}
	want := []any{"2026-12-09T23:00:00Z", "2026-12-16T23:00:00Z"}
	if !reflect.DeepEqual(h.calls[0].args, want) {
		t.Errorf("args %v, want %v", h.calls[0].args, want)
	}
	assertGuardWords(t, h.calls[0].sql)
}

func TestBuildToday(t *testing.T) {
	s := testSettings(t)
	nowT := time.Date(2026, 12, 10, 10, 0, 0, 0, s.Loc)
	var rows []sessionRow
	rows = append(rows, sessionRow{ID: 1, ClassName: "Past", StartsAt: nowT.Add(-time.Hour), EndsAt: nowT, Status: "scheduled"})
	for i := range 8 {
		st := nowT.Add(time.Duration(i+1) * 30 * time.Minute)
		rows = append(rows, sessionRow{ID: int64(10 + i), ClassName: "Later", StartsAt: st, EndsAt: st.Add(time.Hour), Status: "scheduled", SpacesLeft: 2})
	}
	rows = append(rows, sessionRow{ID: 99, ClassName: "Tomorrow", StartsAt: nowT.Add(24 * time.Hour), EndsAt: nowT.Add(25 * time.Hour), Status: "scheduled"})
	c := buildToday(rows, s, nowT)
	list := c["rows"].([]map[string]any)
	if len(list) != 6 {
		t.Fatalf("rows: %d, want 6", len(list))
	}
	for _, r := range list {
		if r["name"] != "Later" {
			t.Errorf("unexpected row %v", r)
		}
	}
	if c["more_href"] != "/schedule" {
		t.Errorf("more_href %v", c["more_href"])
	}
	none := buildToday(rows[:1], s, nowT)
	if len(none["rows"].([]map[string]any)) != 0 || none["empty"] != "No more classes today" {
		t.Errorf("empty today: %v", none)
	}
}
