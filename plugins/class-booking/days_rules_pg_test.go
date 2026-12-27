package main

import (
	"fmt"
	"net/http"
	"testing"
)

func dayRuleBody(id int64, kind string, room int64, weekday int, extra string) string {
	return fmt.Sprintf(`{"id":%d,"kind":%q,"title":"Desk day","room_id":%d,"weekday":%d,"start_local":"08:00","duration_minutes":660,"valid_from":"2020-01-01"%s}`,
		id, kind, room, weekday, extra)
}

func TestDayRuleGeneratesDaySessions(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Desk room","capacity":24}`))
	rule := idOf(t, mustPost(t, "/admin/rules", nil, dayRuleBody(0, "day", room, 2, `,"cancel_hours":6`)))
	if n := count(t, e, `SELECT count(*) FROM cb_rules WHERE id = $1 AND kind = 'day' AND class_id IS NULL AND title = 'Desk day' AND class_name = 'Desk day' AND cancel_hours = 6`, rule); n != 1 {
		t.Fatalf("day rule row not as saved (%d)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_sessions WHERE rule_id = $1`, rule); n < 1 {
		t.Fatal("no sessions generated")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_sessions WHERE rule_id = $1 AND NOT (kind = 'day' AND class_id IS NULL AND class_name = 'Desk day' AND capacity = 24
		AND ends_at - starts_at = interval '660 minutes')`, rule); n != 0 {
		t.Errorf("%d sessions are not day sessions of 24 desks", n)
	}
	// A desk override beats the room capacity.
	rule2 := idOf(t, mustPost(t, "/admin/rules", nil, dayRuleBody(0, "day", room, 3, `,"capacity":6`)))
	if n := count(t, e, `SELECT count(*) FROM cb_sessions WHERE rule_id = $1 AND capacity = 6`, rule2); n < 1 {
		t.Error("rule capacity override not used")
	}
	// The default cancel window is 14 hours.
	if n := count(t, e, `SELECT count(*) FROM cb_rules WHERE id = $1 AND cancel_hours = 14`, rule2); n != 1 {
		t.Error("default cancel_hours is not 14")
	}
}

func TestDayRuleNeedsTitle(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Desk room","capacity":24}`))
	for name, body := range map[string]string{
		"no title":     `{"kind":"day","room_id":%d,"weekday":2,"start_local":"08:00","duration_minutes":660}`,
		"with a class": `{"kind":"day","title":"Desk day","class_id":"c1","room_id":%d,"weekday":2,"start_local":"08:00","duration_minutes":660}`,
		"too long":     `{"kind":"day","title":"Desk day","room_id":%d,"weekday":2,"start_local":"08:00","duration_minutes":1441}`,
		"bad cancel":   `{"kind":"day","title":"Desk day","room_id":%d,"weekday":2,"start_local":"08:00","duration_minutes":660,"cancel_hours":169}`,
		"bad kind":     `{"kind":"room","title":"Desk day","room_id":%d,"weekday":2,"start_local":"08:00","duration_minutes":660}`,
	} {
		code, out := adminPost(t, "/admin/rules", nil, asEditor, fmt.Sprintf(body, room))
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %v, want 400", name, code, out)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_rules`); n != 0 {
		t.Errorf("%d rules saved by refused requests", n)
	}
}

func TestRuleKindImmutable(t *testing.T) {
	pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Desk room","capacity":24}`))
	day := idOf(t, mustPost(t, "/admin/rules", nil, dayRuleBody(0, "day", room, 2, "")))
	class := newRule(t, "c1", "i1", room, 3, "07:00")
	code, _ := adminPost(t, "/admin/rules", nil, asEditor, fmt.Sprintf(
		`{"id":%d,"class_id":"c1","room_id":%d,"weekday":2,"start_local":"08:00","duration_minutes":60}`, day, room))
	if code != http.StatusConflict {
		t.Errorf("day rule saved as class: %d, want 409", code)
	}
	code, _ = adminPost(t, "/admin/rules", nil, asEditor, dayRuleBody(class, "day", room, 3, ""))
	if code != http.StatusConflict {
		t.Errorf("class rule saved as day: %d, want 409", code)
	}
	mustPost(t, "/admin/rules", nil, dayRuleBody(day, "day", room, 2, `,"capacity":10`)) // same kind: fine
}

func TestClassRuleUnchanged(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Studio A","capacity":12}`))
	code, _ := adminPost(t, "/admin/rules", nil, asEditor, fmt.Sprintf(
		`{"room_id":%d,"weekday":1,"start_local":"07:00","duration_minutes":60}`, room))
	if code != http.StatusBadRequest {
		t.Errorf("class rule without a class: %d, want 400", code)
	}
	code, _ = adminPost(t, "/admin/rules", nil, asEditor, fmt.Sprintf(
		`{"class_id":"c1","room_id":%d,"weekday":1,"start_local":"07:00","duration_minutes":660}`, room))
	if code != http.StatusBadRequest {
		t.Errorf("class rule of 660 minutes: %d, want 400", code)
	}
	rule := newRule(t, "c1", "i1", room, 1, "07:00")
	if n := count(t, e, `SELECT count(*) FROM cb_rules WHERE id = $1 AND kind = 'class' AND class_id = 'c1'`, rule); n != 1 {
		t.Error("class rule not stored as a class rule")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_sessions WHERE rule_id = $1 AND kind = 'class' AND class_id = 'c1'`, rule); n < 1 {
		t.Error("class sessions not generated with kind class")
	}
}
