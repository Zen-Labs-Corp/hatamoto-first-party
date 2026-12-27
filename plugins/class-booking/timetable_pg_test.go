package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// pgStudio opens the database with two classes and two instructors known to
// the fake host.
func pgStudio(t *testing.T) *pgEnvT {
	e := openPG(t)
	e.entries = map[string][]fakeEntry{
		"class":      {{ID: "c1", Name: "Vinyasa"}, {ID: "c2", Name: "Pilates"}},
		"instructor": {{ID: "i1", Name: "Ann"}, {ID: "i2", Name: "Ben"}},
	}
	return e
}

func mustPost(t *testing.T, pattern string, pv map[string]string, body string) map[string]any {
	t.Helper()
	code, out := adminPost(t, pattern, pv, asEditor, body)
	if code != http.StatusOK {
		t.Fatalf("POST %s %s: %d %v", pattern, body, code, out)
	}
	return out
}

func idOf(t *testing.T, out map[string]any) int64 {
	t.Helper()
	f, ok := out["id"].(float64)
	if !ok {
		t.Fatalf("no id in %v", out)
	}
	return int64(f)
}

func newRule(t *testing.T, class, instructor string, room int64, weekday int, start string) int64 {
	t.Helper()
	return idOf(t, mustPost(t, "/admin/rules", nil, fmt.Sprintf(
		`{"class_id":%q,"instructor_id":%q,"room_id":%d,"weekday":%d,"start_local":%q,"duration_minutes":60,"valid_from":"2020-01-01"}`,
		class, instructor, room, weekday, start)))
}

// TestPGTimetable creates two rooms and four repeating classes through the
// routes and finds them on the timetable (ISC-6).
func TestPGTimetable(t *testing.T) {
	pgStudio(t)
	a := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Studio A","capacity":12}`))
	b := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Studio B","capacity":8,"active":true}`))
	newRule(t, "c1", "i1", a, 1, "07:00")
	newRule(t, "c1", "i2", a, 2, "07:00")
	newRule(t, "c2", "i1", b, 3, "07:00")
	newRule(t, "c2", "", b, 4, "07:00")

	week := weekStart(now().AddDate(0, 0, 7)).Format(dayLayout)
	code, body := adminGet(t, "/admin/timetable", nil, asEditor, map[string][]string{"week": {week}})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	sessions := body["sessions"].([]any)
	if len(sessions) != 4 {
		t.Fatalf("%d sessions in the week of %s, want 4", len(sessions), week)
	}
	for _, s := range sessions {
		m := s.(map[string]any)
		if m["start"] != "07:00" || m["end"] != "08:00" || m["status"] != "scheduled" || m["booked"] != 0.0 {
			t.Errorf("session = %v", m)
		}
	}
	if n := len(body["rooms"].([]any)); n != 2 {
		t.Errorf("%d rooms", n)
	}
	if n := len(body["rules"].([]any)); n != 4 {
		t.Errorf("%d rules", n)
	}
	if n := len(body["classes"].([]any)); n != 2 {
		t.Errorf("%d classes in the picker", n)
	}
	if body["timezone"] != "UTC" || body["tz_is_default"] != true || body["pickers_unavailable"] != nil {
		t.Errorf("timetable = %v", body)
	}
	// An out of range or unreadable week is a 400.
	if code, _ := adminGet(t, "/admin/timetable", nil, asEditor, map[string][]string{"week": {"soon"}}); code != http.StatusBadRequest {
		t.Errorf("bad week: %d", code)
	}
	// A name already used is a 409.
	if code, _ := adminPost(t, "/admin/rooms", nil, asEditor, `{"name":"Studio A","capacity":3}`); code != http.StatusConflict {
		t.Errorf("duplicate room name: %d, want 409", code)
	}
	// A room that does not exist cannot take a class.
	if code, _ := adminPost(t, "/admin/rules", nil, asEditor, `{"class_id":"c1","room_id":999,"weekday":1,"start_local":"07:00","duration_minutes":60}`); code != http.StatusBadRequest {
		t.Errorf("unknown room: %d, want 400", code)
	}
}

func TestPGRoomDeleteGuard(t *testing.T) {
	pgStudio(t)
	used := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Used","capacity":5}`))
	free := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Free","capacity":5}`))
	newRule(t, "c1", "", used, 1, "07:00")
	id := func(n int64) map[string]string { return map[string]string{"id": fmt.Sprint(n)} }
	if code, _ := adminPost(t, "/admin/rooms/{id}/delete", id(used), asEditor, ""); code != http.StatusConflict {
		t.Errorf("room in use: %d, want 409", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/delete", id(free), asEditor, ""); code != http.StatusOK {
		t.Errorf("free room: %d, want 200", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/delete", id(free), asEditor, ""); code != http.StatusNotFound {
		t.Errorf("deleted room again: %d, want 404", code)
	}
	// Changing a room that has rules is fine; deactivating keeps it.
	mustPost(t, "/admin/rooms", nil, fmt.Sprintf(`{"id":%d,"name":"Used","capacity":6,"active":false}`, used))
}

// bookFirstSession books a customer on the earliest future session.
func bookFirstSession(t *testing.T, e *pgEnvT) (sessionID int64, startsAt time.Time) {
	t.Helper()
	seed(t, e, `INSERT INTO cb_customers (email, name) VALUES ('ann@example.com', 'Ann') ON CONFLICT ON CONSTRAINT cb_customers_email_key DO NOTHING`)
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, (SELECT id FROM cb_customers LIMIT 1), starts_at, ends_at, 'booked', 'credit' FROM cb_sessions ORDER BY starts_at LIMIT 1`)
	sessionID = count(t, e, `SELECT session_id FROM cb_bookings LIMIT 1`)
	secs := count(t, e, `SELECT extract(epoch FROM starts_at)::bigint FROM cb_sessions WHERE id = $1`, sessionID)
	return sessionID, time.Unix(secs, 0).UTC()
}

// TestPGRuleEditKeepsBooked: editing a rule moves the unbooked future
// sessions and leaves the booked one where it is, flagged, and lists it in
// kept (ISC-13).
func TestPGRuleEditKeepsBooked(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Studio A","capacity":12}`))
	rule := newRule(t, "c1", "i1", room, 1, "07:00")
	total := count(t, e, `SELECT count(*) FROM cb_sessions`)
	if total < 2 {
		t.Fatalf("%d sessions generated", total)
	}
	booked, at := bookFirstSession(t, e)

	out := mustPost(t, "/admin/rules", nil, fmt.Sprintf(
		`{"id":%d,"class_id":"c2","instructor_id":"i2","room_id":%d,"weekday":1,"start_local":"08:00","duration_minutes":45,"valid_from":"2020-01-01"}`, rule, room))
	kept := out["kept"].([]any)
	if len(kept) != 1 || int64(kept[0].(map[string]any)["id"].(float64)) != booked {
		t.Fatalf("kept = %v, want session %d", kept, booked)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions`); got != total {
		t.Errorf("%d sessions after the edit, want %d (one kept, the rest regenerated)", got, total)
	}
	if got := count(t, e, `SELECT extract(epoch FROM starts_at)::bigint FROM cb_sessions WHERE id = $1`, booked); got != at.Unix() {
		t.Errorf("the booked session moved")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE id = $1 AND rule_changed AND class_name = 'Vinyasa'`, booked); got != 1 {
		t.Errorf("the booked session is not flagged or lost its class")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions WHERE to_char(starts_at AT TIME ZONE 'UTC', 'HH24:MI') = '08:00' AND class_name = 'Pilates' AND instructor_name = 'Ben' AND NOT rule_changed`); got != total-1 {
		t.Errorf("%d sessions moved to 08:00, want %d", got, total-1)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_bookings`); got != 1 {
		t.Errorf("%d bookings, want 1: a booking must survive", got)
	}
	if got := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'rule_saved' AND actor_role = 'editor'`); got < 2 {
		t.Errorf("%d audit rows", got)
	}
	// The attention list names the kept session.
	_, body := adminGet(t, "/admin/timetable", nil, asEditor, nil)
	if att := body["attention"].(map[string]any)["sessions"].([]any); len(att) != 1 {
		t.Errorf("attention = %v", body["attention"])
	}

	// Deleting the rule deactivates it: the booked session stays, the rest go.
	del := mustPost(t, "/admin/rules/{id}/delete", map[string]string{"id": fmt.Sprint(rule)}, "")
	if len(del["kept"].([]any)) != 1 {
		t.Errorf("delete kept = %v", del["kept"])
	}
	if got := count(t, e, `SELECT count(*) FROM cb_rules WHERE id = $1 AND NOT active`, rule); got != 1 {
		t.Errorf("rule not deactivated")
	}
	if got := count(t, e, `SELECT count(*) FROM cb_sessions`); got != 1 {
		t.Errorf("%d sessions after the delete, want the booked one", got)
	}
	if code, _ := adminPost(t, "/admin/rules/{id}/delete", map[string]string{"id": "99999"}, asEditor, ""); code != http.StatusNotFound {
		t.Errorf("unknown rule: %d, want 404", code)
	}
}

// TestPGRuleChangedMark: a rule save marks a booked session only when the edit
// would change it, a save that changes nothing leaves it unmarked, and moving
// or covering the session clears the mark.
func TestPGRuleChangedMark(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Studio A","capacity":12}`))
	rule := newRule(t, "c1", "i1", room, 1, "07:00")
	booked, at := bookFirstSession(t, e)
	marked := func() int64 { return count(t, e, `SELECT count(*) FROM cb_sessions WHERE rule_changed`) }
	save := func(start, instructor, until string) map[string]any {
		return mustPost(t, "/admin/rules", nil, fmt.Sprintf(
			`{"id":%d,"class_id":"c1","instructor_id":%q,"room_id":%d,"weekday":1,"start_local":%q,"duration_minutes":60,"valid_from":"2020-01-01","valid_until":%q}`,
			rule, instructor, room, start, until))
	}

	out := save("07:00", "i1", now().AddDate(1, 0, 0).Format(dayLayout))
	if kept := out["kept"].([]any); len(kept) != 0 || marked() != 0 {
		t.Fatalf("a save that changes nothing: kept %v, %d marked", kept, marked())
	}
	if out := save("07:00", "i2", ""); len(out["kept"].([]any)) != 1 || marked() != 1 {
		t.Fatalf("an instructor change: kept %v, %d marked", out["kept"], marked())
	}
	// The rule goes back to what the session has: the mark goes.
	if out := save("07:00", "i1", ""); len(out["kept"].([]any)) != 0 || marked() != 0 {
		t.Fatalf("back to the booked state: kept %v, %d marked", out["kept"], marked())
	}

	save("08:00", "i1", "")
	if marked() != 1 {
		t.Fatalf("a time change: %d marked, want 1", marked())
	}
	id := map[string]string{"id": fmt.Sprint(booked)}
	mustPost(t, "/admin/sessions/{id}", id, fmt.Sprintf(`{"date":%q,"start":"09:00","minutes":60,"room_id":%d}`, at.Format(dayLayout), room))
	if marked() != 0 {
		t.Errorf("changing the session left the mark")
	}
	save("09:00", "i2", "")
	save("10:00", "i2", "")
	// A moved session is detached: a later rule edit leaves it unmarked.
	if marked() != 0 {
		t.Errorf("a detached session was marked")
	}
	seed(t, e, `UPDATE cb_sessions SET rule_changed = true, detached = false WHERE id = $1`, booked)
	mustPost(t, "/admin/sessions/{id}/cover", id, `{"instructor_id":"i2"}`)
	if marked() != 0 {
		t.Errorf("a cover left the mark")
	}
}

// TestPGRoomCapacityReachesSessions: a room's capacity goes to its future
// generated classes that use it, never below the bookings, and not to classes
// whose rule or owner set a capacity.
func TestPGRoomCapacityReachesSessions(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Studio A","capacity":12}`))
	rule := newRule(t, "c1", "i1", room, 1, "07:00")
	own := idOf(t, mustPost(t, "/admin/rules", nil, fmt.Sprintf(
		`{"class_id":"c2","room_id":%d,"weekday":2,"start_local":"07:00","duration_minutes":60,"capacity":6,"valid_from":"2020-01-01"}`, room)))
	mustPost(t, "/admin/sessions", nil, fmt.Sprintf(
		`{"class_id":"c1","room_id":%d,"date":%q,"start":"09:00","minutes":60}`, room, futureDay(2)))
	seed(t, e, `INSERT INTO cb_customers (email, name) VALUES ('ann@example.com', 'Ann'), ('ben@example.com', 'Ben')`)
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT s.id, c.id, s.starts_at, s.ends_at, 'booked', 'credit' FROM cb_customers c,
		 (SELECT * FROM cb_sessions WHERE rule_id = $1 ORDER BY starts_at LIMIT 1) s`, rule)
	booked := count(t, e, `SELECT session_id FROM cb_bookings LIMIT 1`)
	save := func(capacity int) {
		mustPost(t, "/admin/rooms", nil, fmt.Sprintf(`{"id":%d,"name":"Studio A","capacity":%d}`, room, capacity))
	}
	caps := func(where string) int64 {
		return count(t, e, `SELECT count(*) FROM cb_sessions s WHERE `+where)
	}
	all := caps(`s.rule_id = ` + fmt.Sprint(rule))

	save(10)
	if got := caps(`s.capacity = 10 AND s.rule_id = ` + fmt.Sprint(rule)); got != all {
		t.Errorf("%d of %d sessions took capacity 10", got, all)
	}
	if got := caps(`s.capacity = 6`); got != caps(`s.rule_id = `+fmt.Sprint(own)) || got == 0 {
		t.Errorf("a rule's own capacity changed: %d", got)
	}
	if got := caps(`s.rule_id IS NULL AND s.capacity = 12`); got != 1 {
		t.Errorf("the one-off class took the room's capacity")
	}
	save(1)
	if got := count(t, e, `SELECT capacity FROM cb_sessions WHERE id = $1`, booked); got != 10 {
		t.Errorf("a class with 2 bookings went to capacity %d", got)
	}
	if got := caps(`s.capacity = 1 AND s.rule_id = ` + fmt.Sprint(rule)); got != all-1 {
		t.Errorf("%d sessions at capacity 1, want %d", got, all-1)
	}
}
