package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const roomHoursStored = `{"exists":true,"hour_price":2000,"half_day_price":9000,"day_price":null}`

// hoursHost answers the stored-prices read and the upsert of a room save.
func hoursHost(t *testing.T, saveErr error) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{}`
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["id"] == "space-1" {
			return `{"id":"space-1","schema_slug":"space"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "none"}
	}
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "INSERT INTO cb_room_hours") {
			return "null", saveErr
		}
		return roomHoursStored, nil
	}
	return h
}

func roomHoursBody(extra string) string {
	return `{"enabled":true,"open_hours":[{"day":1,"opens":"09:00","closes":"17:00"}],"min_minutes":30,"max_minutes":480,"buffer_minutes":0,"lead_minutes":60,"horizon_days":60` + extra + `}`
}

func TestRoomHoursSavePrices(t *testing.T) {
	id := map[string]string{"id": "3"}
	h := hoursHost(t, nil)
	if code, body := adminPost(t, "/admin/rooms/{id}/hours", id, asEditor, roomHoursBody(`,"hour_price":2500`)); code != http.StatusForbidden || body["error"] != "Only the owner can change prices." {
		t.Errorf("editor changed price: %d %v", code, body)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asEditor, roomHoursBody(`,"hour_price":2000,"half_day_price":9000`)); code != http.StatusOK {
		t.Errorf("editor, same prices: %d", code)
	}
	h.calls = nil
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asOwner, roomHoursBody(`,"hour_price":2500,"day_price":15000`)); code != http.StatusOK {
		t.Errorf("owner: %d", code)
	}
	save := h.calls[len(h.calls)-1]
	if !strings.Contains(save.sql, "hold_seq = cb_room_hours.hold_seq + 1") || save.args[9] != int64(2500) || save.args[10] != (*int64)(nil) || *(save.args[11].(*int64)) != 15000 {
		t.Errorf("save args %v", save.args)
	}
}

func TestRoomHoursSaveRefusals(t *testing.T) {
	id := map[string]string{"id": "3"}
	hoursHost(t, nil)
	for name, body := range map[string]string{
		"day 7":          `{"enabled":true,"open_hours":[{"day":7,"opens":"09:00","closes":"17:00"}]}`,
		"closes first":   `{"enabled":true,"open_hours":[{"day":1,"opens":"17:00","closes":"09:00"}]}`,
		"bad time":       `{"enabled":true,"open_hours":[{"day":1,"opens":"9:00","closes":"17:00"}]}`,
		"22 windows":     `{"enabled":true,"open_hours":[` + strings.Repeat(`{"day":1,"opens":"09:00","closes":"10:00"},`, 21) + `{"day":2,"opens":"09:00","closes":"10:00"}]}`,
		"bad step":       roomHoursBody(`,"step_minutes":20`),
		"negative price": roomHoursBody(`,"hour_price":-1`),
		"unknown key":    roomHoursBody(`,"x":1`),
	} {
		code, out := adminPost(t, "/admin/rooms/{id}/hours", id, asOwner, body)
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
		if msg, _ := out["error"].(string); name == "day 7" && !strings.HasSuffix(msg, ".") {
			t.Errorf("%s: error %q is not a plain sentence", name, msg)
		}
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asOwner, roomHoursBody(`,"entry_id":"nope"`)); code != http.StatusBadRequest {
		t.Errorf("unknown entry: %d, want 400", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asViewer, roomHoursBody("")); code != http.StatusForbidden {
		t.Errorf("viewer: %d, want 403", code)
	}
}

func TestRoomHoursSaveDuplicateEntry(t *testing.T) {
	hoursHost(t, &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `duplicate key value violates unique constraint "cb_room_hours_entry_key"`})
	code, _ := adminPost(t, "/admin/rooms/{id}/hours", map[string]string{"id": "3"}, asOwner, roomHoursBody(`,"entry_id":"space-1"`))
	if code != http.StatusConflict {
		t.Errorf("duplicate entry: %d, want 409", code)
	}
}

func TestRoomHoursSaveUnknownRoom(t *testing.T) {
	h := hoursHost(t, nil)
	h.answer = func(call) (string, error) { return `{"exists":false,"hour_price":0}`, nil }
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", map[string]string{"id": "9"}, asOwner, roomHoursBody("")); code != http.StatusNotFound {
		t.Errorf("unknown room: %d, want 404", code)
	}
}

func TestRoomHoursInRoomsGet(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[{"id":1,"hours":{"hour_price":2000}}]`, nil }
	code, body := adminGet(t, "/admin/rooms", nil, asEditor, nil)
	if rooms, _ := body["rooms"].([]any); code != http.StatusOK || len(rooms) != 1 {
		t.Errorf("get: %d %v", code, body)
	}
	assertGuardWords(t, roomsSQL)
	assertGuardWords(t, roomHoursSaveSQL)
}

// A room cannot be enabled while the shortest booking costs less than a card
// payment can take, an editor's first save (price 0) included.
func TestRoomHoursSaveRefusesEnablingBelowMinimum(t *testing.T) {
	id := map[string]string{"id": "3"}
	h := hoursHost(t, nil)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "INSERT INTO cb_room_hours") {
			return "null", nil
		}
		return `{"exists":true,"hour_price":0}`, nil
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asEditor, roomHoursBody("")); code != http.StatusBadRequest {
		t.Errorf("editor enabling a free room: %d, want 400", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asOwner, roomHoursBody(`,"hour_price":50`)); code != http.StatusBadRequest {
		t.Errorf("30 minutes at 0.50 an hour: %d, want 400", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asOwner, roomHoursBody(`,"hour_price":2000,"half_day_price":10`)); code != http.StatusBadRequest {
		t.Errorf("a cap below the minimum: %d, want 400", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asOwner, roomHoursBody(`,"hour_price":100`)); code != http.StatusOK {
		t.Errorf("30 minutes at 1.00 an hour: %d, want 200", code)
	}
	off := strings.Replace(roomHoursBody(""), `"enabled":true`, `"enabled":false`, 1)
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", id, asEditor, off); code != http.StatusOK {
		t.Errorf("disabled save at price 0: %d, want 200", code)
	}
}
