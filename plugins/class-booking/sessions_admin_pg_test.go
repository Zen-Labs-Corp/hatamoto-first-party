package main

import (
	"fmt"
	"net/http"
	"testing"
)

func futureDay(n int) string { return now().AddDate(0, 0, n).Format(dayLayout) }

// TestPGOneOffCoverChange: a one-off session, a cover, and a change that moves
// the session and its bookings in one statement (ISC-6, ISC-7).
func TestPGOneOffCoverChange(t *testing.T) {
	e := pgStudio(t)
	a := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Studio A","capacity":12}`))
	big := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Hall","capacity":30}`))
	tiny := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Nook","capacity":1}`))

	s := idOf(t, mustPost(t, "/admin/sessions", nil, fmt.Sprintf(
		`{"class_id":"c1","instructor_id":"i1","room_id":%d,"date":%q,"start":"18:30","minutes":60}`, a, futureDay(10))))
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE id = $1 AND rule_id IS NULL AND occurs_on IS NULL AND detached AND capacity = 12 AND instructor_name = 'Ann'`, s); got != 1 {
		t.Fatal("the one-off session is not as expected")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'session_added' AND ref_id = $1`, s); got != 1 {
		t.Errorf("%d audit rows for the add", got)
	}

	// Cover: a different instructor, and none.
	id := map[string]string{"id": fmt.Sprint(s)}
	mustPost(t, "/admin/sessions/{id}/cover", id, `{"instructor_id":"i2"}`)
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE id = $1 AND instructor_id = 'i2' AND instructor_name = 'Ben'`, s); got != 1 {
		t.Error("the cover did not change the instructor")
	}
	mustPost(t, "/admin/sessions/{id}/cover", id, `{"instructor_id":""}`)
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE id = $1 AND instructor_id IS NULL AND instructor_name = ''`, s); got != 1 {
		t.Error("an empty cover did not clear the instructor")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'session_cover' AND ref_id = $1 AND actor_role = 'editor'`, s); got != 2 {
		t.Errorf("%d audit rows for the covers", got)
	}

	// Two bookings follow the session when it moves.
	seed(t, e, `INSERT INTO cb_customers (email, name) VALUES ('ann@example.com', 'Ann'), ('ben@example.com', 'Ben')`)
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT $1, c.id, s.starts_at, s.ends_at, 'booked', 'credit' FROM cb_customers c, cb_sessions s WHERE s.id = $1`, s)
	date := futureDay(11)
	out := mustPost(t, "/admin/sessions/{id}", id, fmt.Sprintf(`{"date":%q,"start":"07:15","minutes":45,"room_id":%d}`, date, big))
	if out["bookings"] != 2.0 {
		t.Errorf("change = %v, want 2 bookings moved", out)
	}
	want := date + " 07:15"
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE id = $1 AND to_char(starts_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') = $2
		AND ends_at = starts_at + interval '45 minutes' AND room_id = $3 AND detached AND capacity = 30`, s, want, big); got != 1 {
		t.Error("the session did not move")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_bookings b JOIN cb_sessions x ON x.id = b.session_id WHERE b.starts_at = x.starts_at AND b.ends_at = x.ends_at`); got != 2 {
		t.Errorf("%d bookings match the session's new time, want 2", got)
	}

	// A room that cannot hold the bookings: 409 and nothing written.
	audits := count(t, e, `SELECT count(*) FROM cb_audit`)
	code, _ := adminPost(t, "/admin/sessions/{id}", id, asEditor, fmt.Sprintf(`{"date":%q,"start":"10:00","minutes":30,"room_id":%d}`, futureDay(12), tiny))
	if code != http.StatusConflict {
		t.Errorf("room too small: %d, want 409", code)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE id = $1 AND to_char(starts_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') = $2 AND room_id = $3`, s, want, big); got != 1 {
		t.Error("a refused change moved the session")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_bookings b JOIN cb_sessions x ON x.id = b.session_id WHERE b.starts_at = x.starts_at`); got != 2 {
		t.Error("a refused change moved a booking")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_audit`); got != audits {
		t.Error("a refused change wrote an audit row")
	}
	// Same room, new time: fine, even though the room is full of bookings.
	mustPost(t, "/admin/sessions/{id}", id, fmt.Sprintf(`{"date":%q,"start":"08:00","minutes":45,"room_id":%d}`, date, big))
	if code, _ := adminPost(t, "/admin/sessions/{id}", map[string]string{"id": "99999"}, asEditor, fmt.Sprintf(`{"date":%q,"start":"08:00","minutes":45,"room_id":%d}`, date, big)); code != http.StatusNotFound {
		t.Errorf("unknown session: %d, want 404", code)
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}", id, asEditor, fmt.Sprintf(`{"date":%q,"start":"08:00","minutes":45,"room_id":99999}`, date)); code != http.StatusBadRequest {
		t.Errorf("unknown room: %d, want 400", code)
	}

	// The detail shows the counts and no customer.
	code, body := adminGet(t, "/admin/sessions/{id}", id, asEditor, nil)
	d, _ := body["session"].(map[string]any)
	if code != http.StatusOK || d["booked"] != 2.0 || d["room_name"] != "Hall" || d["start"] != "08:00" || d["date"] != date {
		t.Errorf("detail = %d %v", code, body)
	}

	// A cancelled session cannot be changed or covered (the pay lane cancels).
	seed(t, e, `UPDATE cb_sessions SET status = 'cancelled' WHERE id = $1`, s)
	if code, _ := adminPost(t, "/admin/sessions/{id}/cover", id, asEditor, `{"instructor_id":"i1"}`); code != http.StatusConflict {
		t.Errorf("cover of a cancelled session: %d, want 409", code)
	}
}
