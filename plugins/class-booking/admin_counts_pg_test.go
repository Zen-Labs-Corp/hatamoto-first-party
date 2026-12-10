package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// countsFixture seeds room 1 and one session two days ahead with one booking of
// every status that matters for the places taken: attended, no_show, an
// unexpired and an expired hold, cancelled and late_cancelled.
func countsFixture(t *testing.T, e *pgEnvT) (session int64, day string) {
	t.Helper()
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	session = seedSession(t, e, "c1", 10, start)
	for _, b := range [][2]string{{"attended", ""}, {"no_show", ""}, {"held", "10 minutes"}, {"held", "-10 minutes"}, {"cancelled", ""}, {"late_cancelled", ""}} {
		seedBooking(t, e, session, b[0], b[1])
	}
	return session, start.Format(dayLayout)
}

func TestPGAdminCountsUseTaken(t *testing.T) {
	e := pgStudio(t)
	s, day := countsFixture(t, e)
	// attended, no_show and the unexpired hold take a place; the expired hold,
	// cancelled and late_cancelled do not.
	code, body := adminGet(t, "/admin/sessions/{id}", map[string]string{"id": fmt.Sprint(s)}, asEditor, nil)
	d, _ := body["session"].(map[string]any)
	if code != http.StatusOK || d["booked"] != 3.0 {
		t.Errorf("detail booked = %v (%d), want 3", d["booked"], code)
	}
	code, body = adminGet(t, "/admin/timetable", nil, asEditor, map[string][]string{"week": {day}})
	list, _ := body["sessions"].([]any)
	if code != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["booked"] != 3.0 {
		t.Errorf("timetable = %d %v, want one session with booked 3", code, body["sessions"])
	}
}

func TestPGChangeBumpsClaimSeq(t *testing.T) {
	e := pgStudio(t)
	s, _ := countsFixture(t, e)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room B', 30)`)
	before := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, s)
	mustPost(t, "/admin/sessions/{id}", map[string]string{"id": fmt.Sprint(s)}, fmt.Sprintf(`{"date":%q,"start":"07:00","minutes":60,"room_id":2}`, futureDay(5)))
	if got := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, s); got != before+1 {
		t.Errorf("claim_seq %d, want %d", got, before+1)
	}
	if got := count(t, e, `SELECT capacity FROM cb_sessions WHERE id = $1`, s); got != 30 {
		t.Errorf("capacity %d, want the new room's 30", got)
	}
}

func TestPGChangeRefusedBelowTaken(t *testing.T) {
	e := pgStudio(t)
	s, _ := countsFixture(t, e) // 3 places taken
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room Small', 2), ('Room Fit', 3)`)
	before := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, s)
	code, body := adminPost(t, "/admin/sessions/{id}", map[string]string{"id": fmt.Sprint(s)}, asEditor, fmt.Sprintf(`{"date":%q,"start":"07:00","minutes":60,"room_id":2}`, futureDay(5)))
	if code != http.StatusConflict || body["error"] != "the room is too small for the bookings, or the class just changed: reload and try again" {
		t.Errorf("room below taken: %d %v", code, body)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE id = $1 AND room_id = 1 AND capacity = 10 AND claim_seq = $2`, s, before); got != 1 {
		t.Error("a refused change moved the session")
	}
	// The expired hold and the cancelled rows do not count: a room of 3 fits.
	mustPost(t, "/admin/sessions/{id}", map[string]string{"id": fmt.Sprint(s)}, fmt.Sprintf(`{"date":%q,"start":"07:00","minutes":60,"room_id":3}`, futureDay(5)))
}

func TestPGRoomUpdateKeepsBusySessions(t *testing.T) {
	e := pgStudio(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 10)`)
	seed(t, e, `INSERT INTO cb_rules (class_id, room_id, weekday, start_local, duration_minutes, valid_from) VALUES ('c1', 1, 1, '07:00', 60, '2020-01-01')`)
	mk := func(daysAhead int) int64 {
		start := time.Now().UTC().Add(time.Duration(daysAhead) * 24 * time.Hour).Truncate(time.Hour)
		seed(t, e, `INSERT INTO cb_sessions (rule_id, occurs_on, class_id, room_id, starts_at, ends_at, capacity)
			VALUES (1, $1::date, 'c1', 1, $2::timestamptz, $2::timestamptz + interval '1 hour', 10)`, start.Format(dayLayout), start.Format(time.RFC3339))
		return count(t, e, `SELECT max(id) FROM cb_sessions`)
	}
	busy, empty := mk(2), mk(3)
	for range 3 {
		seedBooking(t, e, busy, "booked", "")
	}
	save := func(capacity int) {
		mustPost(t, "/admin/rooms", nil, fmt.Sprintf(`{"id":1,"name":"Room A","capacity":%d}`, capacity))
	}
	capacityOf := func(id int64) int64 { return count(t, e, `SELECT capacity FROM cb_sessions WHERE id = $1`, id) }
	save(2)
	if capacityOf(busy) != 10 || capacityOf(empty) != 2 {
		t.Errorf("after 2: busy %d empty %d, want 10 and 2", capacityOf(busy), capacityOf(empty))
	}
	if got := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, busy); got != 0 {
		t.Errorf("the untouched session's claim_seq is %d", got)
	}
	if got := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, empty); got != 1 {
		t.Errorf("the lowered session's claim_seq is %d, want 1", got)
	}
	save(5)
	if capacityOf(busy) != 5 || capacityOf(empty) != 5 {
		t.Errorf("after 5: busy %d empty %d, want 5 and 5", capacityOf(busy), capacityOf(empty))
	}
}
