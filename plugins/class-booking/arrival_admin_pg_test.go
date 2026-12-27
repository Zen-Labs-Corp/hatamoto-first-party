package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// TestArrivalEditKeepsClaimSeq: saving a room with only a new arrival text
// leaves every session row as it was.
func TestArrivalEditKeepsClaimSeq(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Desk room","capacity":12}`))
	rule := newRule(t, "c1", "i1", room, 1, "07:00")
	if n := count(t, e, `SELECT count(*) FROM cb_sessions WHERE rule_id = $1`, rule); n < 1 {
		t.Fatal("no sessions generated")
	}
	before := count(t, e, `SELECT sum(claim_seq) + count(DISTINCT updated_at) * 1000 FROM cb_sessions`)
	seed(t, e, `UPDATE cb_sessions SET updated_at = now() - interval '1 hour'`)
	stamp := count(t, e, `SELECT extract(epoch FROM max(updated_at))::bigint FROM cb_sessions`)

	body := fmt.Sprintf(`{"id":%d,"name":"Desk room","capacity":12,"active":true,"arrival_text":"Ring the bell twice.\nSecond floor."}`, room)
	mustPost(t, "/admin/rooms", nil, body)
	if n := count(t, e, `SELECT count(*) FROM cb_rooms WHERE id = $1 AND arrival_text = E'Ring the bell twice.\nSecond floor.'`, room); n != 1 {
		t.Error("arrival text not stored")
	}
	if got := count(t, e, `SELECT sum(claim_seq) + count(DISTINCT updated_at) * 1000 FROM cb_sessions`); got != before {
		t.Errorf("sessions changed: claim_seq/updated_at signature %d, was %d", got, before)
	}
	if got := count(t, e, `SELECT extract(epoch FROM max(updated_at))::bigint FROM cb_sessions`); got != stamp {
		t.Error("a session updated_at moved")
	}
	// Omitted keeps the text; empty clears it.
	mustPost(t, "/admin/rooms", nil, fmt.Sprintf(`{"id":%d,"name":"Desk room","capacity":12}`, room))
	if n := count(t, e, `SELECT count(*) FROM cb_rooms WHERE id = $1 AND arrival_text IS NOT NULL`, room); n != 1 {
		t.Error("an absent arrival_text cleared the stored text")
	}
	mustPost(t, "/admin/rooms", nil, fmt.Sprintf(`{"id":%d,"name":"Desk room","capacity":12,"arrival_text":""}`, room))
	if n := count(t, e, `SELECT count(*) FROM cb_rooms WHERE id = $1 AND arrival_text IS NULL`, room); n != 1 {
		t.Error("an empty arrival_text did not clear the text")
	}
}

func TestArrivalTooLong(t *testing.T) {
	e := pgStudio(t)
	room := idOf(t, mustPost(t, "/admin/rooms", nil, `{"name":"Desk room","capacity":12,"arrival_text":"ok"}`))
	long := strings.Repeat("é", 1001)
	code, out := adminPost(t, "/admin/rooms", nil, asEditor, fmt.Sprintf(`{"id":%d,"name":"Renamed","capacity":12,"arrival_text":%q}`, room, long))
	if code != http.StatusBadRequest {
		t.Fatalf("%d %v, want 400", code, out)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_rooms WHERE id = $1 AND name = 'Desk room' AND arrival_text = 'ok'`, room); n != 1 {
		t.Error("a refused save changed the room")
	}
	mustPost(t, "/admin/rooms", nil, fmt.Sprintf(`{"id":%d,"name":"Desk room","capacity":12,"arrival_text":%q}`, room, strings.Repeat("é", 1000)))
}

func TestArrivalReturnedToStaff(t *testing.T) {
	pgStudio(t)
	mustPost(t, "/admin/rooms", nil, `{"name":"Desk room","capacity":12,"arrival_text":"  Door code 1234. \u0007"}`)
	code, body := adminGet(t, "/admin/rooms", nil, asEditor, nil)
	rooms, _ := body["rooms"].([]any)
	if code != http.StatusOK || len(rooms) != 1 || rooms[0].(map[string]any)["arrival_text"] != "Door code 1234." {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ := adminGet(t, "/admin/rooms", nil, asViewer, nil); code != http.StatusForbidden {
		t.Errorf("viewer: %d, want 403", code)
	}
}
