package main

import (
	"fmt"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// seedSession inserts one scheduled session starting at start in room 1 and
// returns its id.
func seedSession(t *testing.T, e *pgEnvT, class string, capacity int, start time.Time) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO cb_sessions (occurs_on, class_id, class_name, instructor_id, instructor_name, room_id, starts_at, ends_at, capacity, status)
		VALUES ($1::date, $2, $3, 'i1', 'Maya', 1, $4::timestamptz, $4::timestamptz + interval '1 hour', $5, 'scheduled')`,
		start.Format(dayLayout), class, "Class "+class, start.UTC().Format(time.RFC3339), capacity)
	return count(t, e, `SELECT max(id) FROM cb_sessions`)
}

// seedBooking inserts one booking of the session for a fresh customer.
func seedBooking(t *testing.T, e *pgEnvT, session int64, status, holdExpiry string) {
	t.Helper()
	n := count(t, e, `SELECT count(*) FROM cb_customers`) + 1
	seed(t, e, `INSERT INTO cb_customers (email, name) VALUES ($1, 'Pat')`, fmt.Sprintf("pat%d@example.com", n))
	id := count(t, e, `SELECT max(id) FROM cb_customers`)
	cols, vals := "", ""
	if holdExpiry != "" {
		cols, vals = ", hold_expires_at", ", now() + interval '"+holdExpiry+"'"
	}
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, status, source, starts_at, ends_at`+cols+`)
		SELECT id, $2, $3, 'desk', starts_at, ends_at`+vals+` FROM cb_sessions WHERE id = $1`, session, id, status)
}

func TestPGSpacesLeft(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"Europe/Berlin"}`
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 10)`)
	start := time.Now().Add(36 * time.Hour).Truncate(time.Hour)
	five := seedSession(t, e, "c1", 5, start)
	two := seedSession(t, e, "c2", 2, start.Add(time.Hour))
	for _, id := range []int64{five, two} {
		for _, b := range [][2]string{{"booked", ""}, {"attended", ""}, {"no_show", ""}, {"held", "10 minutes"}, {"held", "-10 minutes"},
			{"cancelled", ""}, {"late_cancelled", ""}, {"cancelled_by_studio", ""}} {
			seedBooking(t, e, id, b[0], b[1])
		}
	}
	rows, latest, err := loadWindow(start.Add(-time.Hour), start.Add(3*time.Hour))
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	if latest == nil || !latest.Equal(start.Add(time.Hour)) {
		t.Errorf("latest %v, want %v", latest, start.Add(time.Hour))
	}
	// 5 - (booked, attended, no_show, live hold) = 1; capacity 2 never goes negative.
	if rows[0].ID != five || rows[0].SpacesLeft != 1 || rows[1].ID != two || rows[1].SpacesLeft != 0 {
		t.Errorf("spaces left: %+v", rows)
	}
	if rows[0].RoomName != "Studio A" || rows[0].InstructorID == nil || *rows[0].InstructorID != "i1" {
		t.Errorf("row fields: %+v", rows[0])
	}
}

func TestPGScheduleOneQuery(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"Europe/Berlin","booking_opens_days":14}`
	for _, r := range []string{"Studio A", "Studio B", "Studio C"} {
		seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ($1, 12)`, r)
	}
	// 3 rooms x 6 sessions a day x 7 days = 126 sessions, 200 bookings in all.
	seed(t, e, `INSERT INTO cb_sessions (occurs_on, class_id, class_name, instructor_id, instructor_name, room_id, starts_at, ends_at, capacity, status)
		SELECT d::date, 'c' || (h % 3), 'Class ' || (h % 3), 'i1', 'Maya', r.id,
		       (d::date + make_time(6 + h * 2, 0, 0)) AT TIME ZONE 'UTC', (d::date + make_time(7 + h * 2, 0, 0)) AT TIME ZONE 'UTC', 12, 'scheduled'
		FROM generate_series(current_date + 1, current_date + 7, interval '1 day') d, generate_series(0, 5) h, cb_rooms r`)
	seed(t, e, `INSERT INTO cb_customers (email, name) SELECT 'p' || g || '@example.com', 'Pat' FROM generate_series(1, 200) g`)
	// One booking on every session, a second one on the first 74.
	for _, shift := range []int{0, 126} {
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, status, source, starts_at, ends_at)
			SELECT s.id, c.id, 'booked', 'desk', s.starts_at, s.ends_at
			FROM (SELECT id, starts_at, ends_at, row_number() OVER (ORDER BY id) n FROM cb_sessions) s
			JOIN (SELECT id, row_number() OVER (ORDER BY id) n FROM cb_customers) c ON c.n = s.n + $1::int`, shift)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_bookings`); got != 200 {
		t.Fatalf("fixture has %d bookings, want 200", got)
	}

	inner := callHost
	queries := 0
	callHost = func(fn string, a, o any) error {
		if fn == sdk.FnDBQuery {
			queries++
		}
		return inner(fn, a, o)
	}
	started := time.Now()
	out, err := pageFilter(sdk.PageContext{Path: "/schedule", Blocks: []sdk.Block{{ID: "s1", Type: "class_schedule"}}})
	elapsed := time.Since(started)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Content["days"] == nil {
		t.Fatalf("page: %+v, %v", out.Blocks, err)
	}
	if queries != 1 {
		t.Errorf("%d db.query calls, want 1", queries)
	}
	total := 0
	for _, d := range out.Blocks[0].Content["days"].([]map[string]any) {
		total += len(d["rows"].([]map[string]any))
	}
	loc := berlin(t)
	nowT := time.Now().In(loc)
	from := time.Date(nowT.Year(), nowT.Month(), nowT.Day(), 0, 0, 0, 0, loc)
	want := count(t, e, `SELECT count(*) FROM cb_sessions WHERE starts_at >= $1::timestamptz AND starts_at < $2::timestamptz`,
		from.UTC().Format(time.RFC3339), from.AddDate(0, 0, 7).UTC().Format(time.RFC3339))
	if want < 90 || int64(total) != want {
		t.Errorf("%d rows in the week, want %d (at least 90)", total, want)
	}
	t.Logf("render took %s for %d rows", elapsed, total)
	if !testing.Short() && elapsed > 50*time.Millisecond {
		t.Errorf("render took %s, want under 50ms", elapsed)
	}
}

func TestPGUpcoming(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"Europe/Berlin"}`
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 10)`)
	now := time.Now()
	ok1 := seedSession(t, e, "c1", 5, now.Add(24*time.Hour))
	ok2 := seedSession(t, e, "c1", 5, now.Add(48*time.Hour))
	seedSession(t, e, "c1", 5, now.Add(-2*time.Hour))   // past
	seedSession(t, e, "c1", 5, now.Add(9*24*time.Hour)) // beyond 7 days
	cancelled := seedSession(t, e, "c1", 5, now.Add(30*time.Hour))
	seed(t, e, `UPDATE cb_sessions SET status = 'cancelled' WHERE id = $1`, cancelled)
	seedSession(t, e, "c2", 5, now.Add(26*time.Hour)) // another class, same instructor

	rows, err := loadUpcoming("class_id", "c1", 5)
	if err != nil || len(rows) != 2 || rows[0].ID != ok1 || rows[1].ID != ok2 {
		t.Errorf("class: %+v, %v", rows, err)
	}
	rows, err = loadUpcoming("instructor_id", "i1", 8)
	if err != nil || len(rows) != 3 {
		t.Errorf("instructor: %d rows, %v", len(rows), err)
	}
	if rows, _ := loadUpcoming("class_id", "c1", 1); len(rows) != 1 {
		t.Errorf("limit: %d rows", len(rows))
	}
}
