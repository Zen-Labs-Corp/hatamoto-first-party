package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func intPtr(n int) *int { return &n }

// roomsAt is a Monday 09:30 in the studio zone.
func roomsAt() (time.Time, settings) {
	s := defaultSettings()
	s.Loc = time.UTC
	return time.Date(2026, 12, 7, 9, 30, 0, 0, time.UTC), s
}

func roomRows() []roomHours {
	open := []openWindow{{Day: 1, Opens: "08:00", Closes: "14:00"}}
	return []roomHours{
		{RoomID: 12, Name: "Canal Room", Capacity: 4, OpenHours: open, StepMinutes: intPtr(60), MinMinutes: 30, MaxMinutes: 480, LeadMinutes: 0, HorizonDays: 60,
			HourPrice: 2500, EntryID: ptr("space-canal"), Busy: []busyRow{{
				Start: time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), Kind: "booking"}}},
		{RoomID: 13, Name: "Garden Room", Capacity: 1, OpenHours: open, StepMinutes: intPtr(60), MinMinutes: 30, MaxMinutes: 480, LeadMinutes: 0, HorizonDays: 60,
			HourPrice: 4000, CancelWindowHours: intPtr(48)},
	}
}

func roomSpaces() map[string]spaceEntry {
	e := spaceEntry{ID: "space-canal", Name: "Canal Room", Path: "/canal-room"}
	e.Attributes.Capacity = 6
	return map[string]spaceEntry{"space-canal": e}
}

func roomsHTML(t *testing.T, q map[string]string) string {
	t.Helper()
	at, s := roomsAt()
	return renderSection(t, "room_availability", buildRooms(q, s, at, roomRows(), roomSpaces()))
}

func TestRoomsSectionGolden(t *testing.T) {
	out := roomsHTML(t, map[string]string{"day": "2026-12-07", "length": "120"})
	golden, err := os.ReadFile("testdata/room_availability.golden.html")
	if err != nil {
		t.Fatal(err)
	}
	if out != string(golden) {
		t.Errorf("room_availability HTML changed:\n%s", out)
	}
}

// ISC-5: a free start is a link, a past or taken one is not, there is no script.
func TestRoomsSlotsAreLinksOnlyWhenFree(t *testing.T) {
	out := roomsHTML(t, map[string]string{"day": "2026-12-07", "length": "120"})
	canal := out[strings.Index(out, "Canal Room</a>"):strings.Index(out, "Garden Room")]
	has(t, "canal", canal, []string{
		`<a class="cb-slot is-free" href="/book?step=room&amp;room=12&amp;day=2026-12-07&amp;time=12:00&amp;length=120">12:00 <span>free</span></a>`,
		`<span class="cb-slot is-past">08:00 <span>past</span></span>`,
		`<span class="cb-slot is-past">09:00 <span>past</span></span>`,
		`<span class="cb-slot is-booked">10:00 <span>taken</span></span>`,
		`<span class="cb-slot is-booked">11:00 <span>taken</span></span>`,
	}, `href="/book?step=room&amp;room=12&amp;day=2026-12-07&amp;time=10:00`, `time=08:00`, "<script")
	has(t, "garden", out[strings.Index(out, "Garden Room"):], []string{`room=13&amp;day=2026-12-07&amp;time=10:00&amp;length=120`})
}

func TestRoomsContentFacts(t *testing.T) {
	out := roomsHTML(t, map[string]string{"day": "2026-12-07", "length": "120"})
	has(t, "facts", out, []string{`<a href="/canal-room">Canal Room</a>`, "6 people, EUR 25 an hour", "1 person, EUR 40 an hour",
		"Free to cancel up to 48 hours before.", "Mon 7 Dec", `<option value="120" selected>2 hours</option>`, `<option value="90">1.5 hours</option>`,
		`<form class="cb-rooms-form" method="get" action="">`, `name="day" value="2026-12-07"`}, "Earlier day")
	has(t, "later", out, []string{`href="/meeting-rooms?day=2026-12-08&amp;length=120"`})
	// A later day links back; a past day and a malformed length fall back.
	out = roomsHTML(t, map[string]string{"day": "2026-12-14", "length": "77"})
	has(t, "next week", out, []string{`href="/meeting-rooms?day=2026-12-13&amp;length=60"`, "Mon 14 Dec", `<option value="60" selected>1 hour</option>`})
	out = roomsHTML(t, map[string]string{"day": "2020-01-01"})
	has(t, "past day", out, []string{"Mon 7 Dec"}, "Earlier day")
	out = roomsHTML(t, map[string]string{"day": "nonsense"})
	has(t, "bad day", out, []string{"Mon 7 Dec"})
}

func TestRoomsLengthAndFilter(t *testing.T) {
	at, s := roomsAt()
	// Only one room is passed when the page was filtered; the form keeps the key.
	c := buildRooms(map[string]string{"room": "13", "day": "2026-12-07"}, s, at, roomRows()[1:], nil)
	out := renderSection(t, "room_availability", c)
	has(t, "filtered", out, []string{`<input type="hidden" name="room" value="13">`, "Garden Room", `href="/meeting-rooms?day=2026-12-08&amp;length=60&amp;room=13"`}, "Canal Room")
	// An unknown room key shows no room and a message.
	out = renderSection(t, "room_availability", buildRooms(map[string]string{"room": "999"}, s, at, nil, nil))
	has(t, "unknown", out, []string{"That room cannot be booked by the hour."}, "cb-room-row")
	// A length no room can book shows the reason, no times.
	out = renderSection(t, "room_availability", buildRooms(map[string]string{"day": "2026-12-07", "length": "30"}, s, at, func() []roomHours {
		r := roomRows()
		r[0].MinMinutes = 60
		return r
	}(), nil))
	has(t, "too short", out, []string{"No start times for 30 min on this day."})
	has(t, "empty", renderSection(t, "room_availability", buildRooms(nil, s, at, nil, nil)), []string{"No rooms can be booked by the hour yet."}, "<form")
}

// A day with a clock change lists the real starts: the hour that does not
// exist is skipped, the one that happens twice is listed once.
func TestRoomsDSTDays(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no tz data")
	}
	s := defaultSettings()
	s.Loc = berlin
	at := time.Date(2026, 3, 20, 10, 0, 0, 0, berlin)
	row := func(day int) []roomHours {
		return []roomHours{{RoomID: 1, Name: "Canal Room", Capacity: 2, StepMinutes: intPtr(60), MinMinutes: 30, MaxMinutes: 480, HorizonDays: 365, HourPrice: 1000,
			OpenHours: []openWindow{{Day: day, Opens: "01:00", Closes: "05:00"}}}}
	}
	labels := func(day string, wd int, q map[string]string) string {
		q["day"], q["length"] = day, "60"
		out := renderSection(t, "room_availability", buildRooms(q, s, at, row(wd), nil))
		var ls []string
		for _, part := range strings.Split(out, `class="cb-slot `)[1:] {
			ls = append(ls, between(part, ">", " <"))
		}
		return strings.Join(ls, ",")
	}
	if got := labels("2026-03-29", 0, map[string]string{}); got != "01:00,03:00,04:00" {
		t.Errorf("spring forward: %q", got)
	}
	at = time.Date(2026, 10, 20, 10, 0, 0, 0, berlin)
	if got := labels("2026-10-25", 0, map[string]string{}); got != "01:00,02:00,03:00,04:00" {
		t.Errorf("fall back: %q", got)
	}
	has(t, "label", renderSection(t, "room_availability", buildRooms(map[string]string{"day": "2026-03-29"}, s, time.Date(2026, 3, 20, 10, 0, 0, 0, berlin), row(0), nil)), []string{"Sun 29 Mar"})
}

func TestRoomsSectionNoScript(t *testing.T) {
	b, err := os.ReadFile("sections/room_availability.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "<script") {
		t.Error("the section template has a script")
	}
}
