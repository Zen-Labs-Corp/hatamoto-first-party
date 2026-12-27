package main

import (
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// ISC-6: the page of six rooms is one database statement, whatever the
// number of rooms, and shows each room's real busy spans.
func TestRoomsContentOneQuery(t *testing.T) {
	e := openPG(t)
	var days []string
	for d := range 7 {
		days = append(days, `{"day":`+strconv.Itoa(d)+`,"opens":"08:00","closes":"18:00"}`)
	}
	hours := "[" + strings.Join(days, ",") + "]"
	for i := range 6 {
		seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ($1, 4)`, "Room "+strconv.Itoa(i))
		seed(t, e, `INSERT INTO cb_room_hours (room_id, enabled, open_hours, hour_price, step_minutes) VALUES ((SELECT max(id) FROM cb_rooms), true, $1::jsonb, 2000, 60)`, hours)
	}
	s := pgSettings()
	day := dayStart(time.Now().UTC().AddDate(0, 0, 2), s.Loc)
	cust := addCustomer(t, e, true)
	// 10:00-11:00 is taken in the first room only.
	seed(t, e, `INSERT INTO cb_bookings (room_id, customer_id, starts_at, ends_at, status, source) VALUES ((SELECT min(id) FROM cb_rooms), $1, $2::timestamptz, $3::timestamptz, 'booked', 'card')`,
		cust, day.Add(10*time.Hour).Format(time.RFC3339), day.Add(11*time.Hour).Format(time.RFC3339))

	var queries atomic.Int32
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery || fn == sdk.FnDBExec {
			queries.Add(1)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })

	q := map[string]string{"day": day.Format(dayLayout), "length": "60"}
	c, err := roomsContent(q, s, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if n := queries.Load(); n != 1 {
		t.Errorf("%d database statements for 6 rooms, want 1", n)
	}
	out := renderSection(t, "room_availability", c)
	if got := strings.Count(out, `class="cb-room-row"`); got != 6 {
		t.Errorf("%d rooms listed, want 6", got)
	}
	if got := strings.Count(out, `is-booked">10:00 <span>taken`); got != 1 {
		t.Errorf("%d taken 10:00 starts, want 1", got)
	}
	if got := strings.Count(out, `time=10:00&amp;length=60"`); got != 5 {
		t.Errorf("%d free 10:00 links, want 5", got)
	}
	// The page filter places the section and fails open.
	queries.Store(0)
	p := roomsPageFilter(sdk.PageContext{Path: pathRooms, Query: q})
	if len(p.Blocks) != 1 || p.Blocks[0].Type != typeRoomAvailability {
		t.Errorf("blocks = %+v", p.Blocks)
	}
	if n := queries.Load(); n != 1 {
		t.Errorf("%d statements on the page, want 1", n)
	}
	// One room by id, one by an unknown key.
	id := count(t, e, `SELECT min(id) FROM cb_rooms`)
	c, err = roomsContent(map[string]string{"day": q["day"], "room": strconv.FormatInt(id, 10)}, s, time.Now())
	if err != nil || len(c["rooms"].([]map[string]any)) != 1 {
		t.Errorf("one room: %v %v", c, err)
	}
	c, err = roomsContent(map[string]string{"room": "999999"}, s, time.Now())
	if err != nil || len(c["rooms"].([]map[string]any)) != 0 {
		t.Errorf("unknown room: %v %v", c, err)
	}
}

// Without any hourly room the page says so, and a database error leaves the
// page as it was.
func TestRoomsPageEmptyAndFailOpen(t *testing.T) {
	openPG(t)
	c, err := roomsContent(nil, pgSettings(), time.Now())
	if err != nil || c["empty"] == nil {
		t.Errorf("no rooms: %v %v", c, err)
	}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	in := sdk.PageContext{Path: pathRooms}
	if out := roomsPageFilter(in); len(out.Blocks) != 0 {
		t.Errorf("page changed on a database error: %+v", out.Blocks)
	}
}

// The room link query behind the space entry's structured data: an active
// room whose hours name the entry.
func TestRoomLinkedSQL(t *testing.T) {
	r := newRoomRig(t)
	linked := func(id string) bool {
		t.Helper()
		var ok bool
		if err := dbJSON(roomLinkedSQL, &ok, id); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if linked("space-canal") {
		t.Error("linked before the entry is named")
	}
	seed(t, r.e, `UPDATE cb_room_hours SET entry_id = 'space-canal' WHERE room_id = $1`, r.room)
	if !linked("space-canal") || linked("space-other") {
		t.Error("the entry is not linked, or another one is")
	}
	seed(t, r.e, `UPDATE cb_rooms SET active = false WHERE id = $1`, r.room)
	if linked("space-canal") {
		t.Error("an inactive room is linked")
	}
}
