package main

import (
	"fmt"
	"testing"
	"time"
)

// hourlyFixture seeds two hourly rooms, a customer and one busy span of each
// kind on Studio: a booking, a block and a class session.
func hourlyFixture(t *testing.T, e *pgEnvT) (studio, board int64, day time.Time) {
	t.Helper()
	day = time.Date(2030, 3, 4, 0, 0, 0, 0, time.UTC)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio', 10), ('Boardroom', 8), ('Plain', 4)`)
	studio = count(t, e, `SELECT id FROM cb_rooms WHERE name = 'Studio'`)
	board = count(t, e, `SELECT id FROM cb_rooms WHERE name = 'Boardroom'`)
	seed(t, e, `INSERT INTO cb_room_hours (room_id, enabled, open_hours, hour_price, half_day_price, entry_id, buffer_minutes)
	  VALUES ($1, true, '[{"day":1,"opens":"08:00","closes":"18:00"}]', 2500, 9000, 'space-studio', 15)`, studio)
	seed(t, e, `INSERT INTO cb_room_hours (room_id, enabled, hour_price, step_minutes, cancel_window_hours) VALUES ($1, true, 4000, 60, 48)`, board)
	seed(t, e, `INSERT INTO cb_room_hours (room_id, enabled, hour_price) VALUES ((SELECT id FROM cb_rooms WHERE name = 'Plain'), false, 100)`)
	seed(t, e, `INSERT INTO cb_customers (email) VALUES ('a@example.com')`)
	cust := count(t, e, `SELECT max(id) FROM cb_customers`)
	const bk = `INSERT INTO cb_bookings (room_id, customer_id, starts_at, ends_at, status, source, hold_expires_at) VALUES ($1, $2, $3::timestamptz, $4::timestamptz, $5, 'card', $6::timestamptz)`
	at := func(h int) string { return day.Add(time.Duration(h) * time.Hour).Format(time.RFC3339) }
	seed(t, e, bk, studio, cust, at(9), at(10), "booked", nil)
	seed(t, e, bk, studio, cust, at(11), at(12), "held", day.Add(1000*24*time.Hour).Format(time.RFC3339))
	seed(t, e, bk, studio, cust, at(13), at(14), "held", "2000-01-01T00:00:00Z") // lapsed
	seed(t, e, bk, studio, cust, at(15), at(16), "cancelled", nil)
	seed(t, e, `INSERT INTO cb_room_blocks (room_id, starts_at, ends_at) VALUES ($1, $2::timestamptz, $3::timestamptz)`, studio, at(16), at(17))
	seed(t, e, `INSERT INTO cb_sessions (class_id, room_id, starts_at, ends_at, capacity) VALUES ('yoga', $1, $2::timestamptz, $3::timestamptz, 10)`, studio, at(17), at(18))
	return studio, board, day
}

func TestPGHourlyStoreDay(t *testing.T) {
	e := openPG(t)
	studio, board, day := hourlyFixture(t, e)

	rooms, err := loadRoomDay(day, day.Add(24*time.Hour), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) != 2 || rooms[0].Name != "Boardroom" || rooms[1].Name != "Studio" {
		t.Fatalf("rooms = %+v, want Boardroom and Studio only (disabled room left out)", rooms)
	}
	if rooms[0].RoomID != board || len(rooms[0].Busy) != 0 || rooms[0].HourPrice != 4000 || *rooms[0].StepMinutes != 60 {
		t.Errorf("boardroom = %+v", rooms[0])
	}
	st := rooms[1]
	if st.RoomID != studio || st.Capacity != 10 || len(st.OpenHours) != 1 || st.OpenHours[0] != (openWindow{Day: 1, Opens: "08:00", Closes: "18:00"}) {
		t.Errorf("studio = %+v", st)
	}
	if st.HalfDayPrice == nil || *st.HalfDayPrice != 9000 || st.DayPrice != nil || st.EntryID == nil || *st.EntryID != "space-studio" {
		t.Errorf("studio prices/entry = %+v", st)
	}
	kinds := map[string]int{}
	for _, b := range st.Busy {
		kinds[b.Kind]++
	}
	// The booked one and the live hold; the lapsed hold and the cancelled booking do not block.
	if len(st.Busy) != 4 || kinds["booking"] != 2 || kinds["block"] != 1 || kinds["session"] != 1 {
		t.Errorf("studio busy = %+v", st.Busy)
	}
	if !st.Busy[0].Start.Equal(day.Add(9*time.Hour)) || st.Busy[0].Kind != "booking" {
		t.Errorf("first busy = %+v", st.Busy[0])
	}

	one, err := loadRoomDay(day, day.Add(24*time.Hour), board)
	if err != nil || len(one) != 1 || one[0].RoomID != board {
		t.Errorf("one room = %+v, %v", one, err)
	}
	// A day without spans still lists the rooms.
	empty, err := loadRoomDay(day.AddDate(0, 0, 30), day.AddDate(0, 0, 31), 0)
	if err != nil || len(empty) != 2 || len(empty[1].Busy) != 0 {
		t.Errorf("empty day = %+v, %v", empty, err)
	}
	// ISC-6: the same statement serves any number of rooms.
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) SELECT 'Extra ' || g, 2 FROM generate_series(1, 20) g`)
	seed(t, e, `INSERT INTO cb_room_hours (room_id, enabled, hour_price) SELECT id, true, 100 FROM cb_rooms WHERE name LIKE 'Extra %'`)
	if all, err := loadRoomDay(day, day.Add(24*time.Hour), 0); err != nil || len(all) != 22 {
		t.Errorf("22 rooms = %d, %v", len(all), err)
	}
}

func TestPGHourlyStoreRules(t *testing.T) {
	e := openPG(t)
	studio, board, _ := hourlyFixture(t, e)
	s := defaultSettings()
	s.RoomStepMinutesDefault = 15

	h, err := loadRoomHours(studio)
	if err != nil || h == nil {
		t.Fatalf("loadRoomHours = %v, %v", h, err)
	}
	r := h.rules(s)
	if r.Step != 15*time.Minute || r.Buffer != 15*time.Minute || r.Min != 30*time.Minute || r.Max != 8*time.Hour || len(r.Open) != 1 || r.Open[0].Day != time.Monday {
		t.Errorf("studio rules = %+v", r)
	}
	if h.cancelWindow(s) != 24*time.Hour {
		t.Errorf("studio cancel window = %v, want the setting", h.cancelWindow(s))
	}
	b, _ := loadRoomHours(board)
	if b.rules(s).Step != time.Hour || b.cancelWindow(s) != 48*time.Hour {
		t.Errorf("boardroom own step and window not used: %+v", b.rules(s))
	}
	plain := count(t, e, `SELECT id FROM cb_rooms WHERE name = 'Plain'`)
	if h, err := loadRoomHours(plain); err != nil || h != nil {
		t.Errorf("a disabled room = %+v, %v, want nil", h, err)
	}
	if h, err := loadRoomHours(plain + 1000); err != nil || h != nil {
		t.Errorf("an unknown room = %+v, %v, want nil", h, err)
	}
	day := time.Date(2030, 3, 4, 0, 0, 0, 0, time.UTC)
	rooms, _ := loadRoomDay(day, day.Add(24*time.Hour), studio)
	busy := rooms[0].busy()
	buffered := 0
	for _, x := range busy {
		if x.Buffered {
			buffered++
		}
	}
	if len(busy) != len(rooms[0].Busy) || buffered != 2 {
		t.Errorf("busy = %+v, want the two live bookings buffered", busy)
	}
}

func TestPGHourlyRoomByKey(t *testing.T) {
	e := openPG(t)
	studio, _, _ := hourlyFixture(t, e)
	e.entries = map[string][]fakeEntry{"space": {
		{ID: "space-studio", Name: "Studio", Slug: "studio-room", Attributes: map[string]any{"capacity": 10, "size_m2": 32.5, "equipment": []string{"screen"}}},
		{ID: "space-other", Name: "Other", Slug: "other-room"},
	}}
	for key, want := range map[string]bool{
		fmt.Sprint(studio): true, "space-studio": true, "studio-room": true,
		"other-room": false, "space-other": false, "999999": false, "": false, "no such!": false,
	} {
		id, ok, err := roomByKey(key)
		if err != nil || ok != want || (ok && id != studio) {
			t.Errorf("roomByKey(%q) = %d, %v, %v; want ok=%v", key, id, ok, err, want)
		}
	}
	sp, err := spaceBySlug("studio-room")
	if err != nil || sp == nil || sp.Attributes.Capacity != 10 || sp.Attributes.SizeM2 != 32.5 || sp.Path != "/studio-room" {
		t.Errorf("spaceBySlug = %+v, %v", sp, err)
	}
	if sp, err := spaceBySlug("nope"); err != nil || sp != nil {
		t.Errorf("unknown slug = %+v, %v", sp, err)
	}
	if sp, err := getSpace("space-studio"); err != nil || sp == nil || sp.Name != "Studio" {
		t.Errorf("getSpace = %+v, %v", sp, err)
	}
	all, err := listSpaces()
	if err != nil || len(all) != 2 || all["space-studio"].Attributes.Equipment[0] != "screen" {
		t.Errorf("listSpaces = %+v, %v", all, err)
	}
}
