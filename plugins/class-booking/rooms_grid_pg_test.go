package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func blockBody(from, to time.Time, note string) string {
	return fmt.Sprintf(`{"starts_at":%q,"ends_at":%q,"note":%q}`, from.Format(time.RFC3339), to.Format(time.RFC3339), note)
}

// TestRoomsGridLocalDay: only the bookings and blocks that touch the Berlin day,
// names but no address, how each booking is paid.
func TestRoomsGridLocalDay(t *testing.T) {
	r := newRoomRig(t)
	r.e.settings = `{"timezone":"Europe/Berlin","rooms_grid_from":"07:00","rooms_grid_to":"21:00"}`
	cust := addCustomer(t, r.e, true)
	seed(t, r.e, `UPDATE cb_customers SET name = 'Grace Hopper' WHERE id = $1`, cust)
	// 2030-06-15 in Berlin (UTC+2) runs from 06-14 22:00 to 06-15 22:00 UTC.
	day := time.Date(2030, 6, 15, 0, 0, 0, 0, time.UTC)
	book := func(h, source, status string, from time.Time) {
		seed(t, r.e, `INSERT INTO cb_bookings (session_id, room_id, customer_id, starts_at, ends_at, status, source, price_cents)
		  VALUES (NULL, $1, $2, $3::timestamptz, $3::timestamptz + interval '1 hour', $4, $5, 2500)`, r.room, cust, from.Format(time.RFC3339), status, source)
	}
	book("in", "desk", "booked", day.Add(8*time.Hour))                   // 10:00 local
	book("card", "card", "booked", day.Add(10*time.Hour))                // 12:00 local
	book("plan", "credit", "booked", day.Add(12*time.Hour))              // 14:00 local
	book("gone", "desk", "cancelled", day.Add(14*time.Hour))             // cancelled: not shown
	book("late", "desk", "booked", day.Add(22*time.Hour+30*time.Minute)) // 00:30 on the 16th local
	book("early", "desk", "booked", day.Add(-3*time.Hour))               // 23:00 on the 14th local
	seed(t, r.e, `INSERT INTO cb_room_blocks (room_id, starts_at, ends_at, note) VALUES ($1, $2::timestamptz, $3::timestamptz, 'Cleaning')`,
		r.room, day.Add(15*time.Hour).Format(time.RFC3339), day.Add(16*time.Hour).Format(time.RFC3339))
	seed(t, r.e, `INSERT INTO cb_room_blocks (room_id, starts_at, ends_at, note) VALUES ($1, $2::timestamptz, $3::timestamptz, 'Next day')`,
		r.room, day.Add(30*time.Hour).Format(time.RFC3339), day.Add(31*time.Hour).Format(time.RFC3339))

	code, body := adminGet(t, "/admin/rooms/grid", nil, asEditor, map[string][]string{"day": {"2030-06-15"}})
	if code != http.StatusOK || body["from"] != "07:00" || body["to"] != "21:00" || body["day"] != "2030-06-15" {
		t.Fatalf("%d %v", code, body)
	}
	rooms, _ := body["rooms"].([]any)
	if len(rooms) != 1 {
		t.Fatalf("rooms %v", body["rooms"])
	}
	room, _ := rooms[0].(map[string]any)
	bookings, _ := room["bookings"].([]any)
	blocks, _ := room["blocks"].([]any)
	if len(bookings) != 3 || len(blocks) != 1 {
		t.Fatalf("%d bookings, %d blocks, want 3 and 1: %v", len(bookings), len(blocks), room)
	}
	var paid []string
	for _, b := range bookings {
		row, _ := b.(map[string]any)
		paid = append(paid, row["paid_with"].(string))
		if row["customer_name"] != "Grace Hopper" {
			t.Errorf("customer_name %v", row["customer_name"])
		}
		if _, leaked := row["email"]; leaked || strings.Contains(fmt.Sprint(row), "@") {
			t.Errorf("an address is in the grid row: %v", row)
		}
	}
	if strings.Join(paid, ",") != "at the desk,card,plan hours" {
		t.Errorf("paid with %v", paid)
	}
	if code, _ := adminGet(t, "/admin/rooms/grid", nil, asEditor, map[string][]string{"day": {"15.06.2030"}}); code != http.StatusBadRequest {
		t.Errorf("bad day: %d, want 400", code)
	}
}

func TestRoomBlockOverBookingIsTaken(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	if res := r.hold(t, c, r.at(14, 0), 60); res.Reason != "ok" {
		t.Fatalf("%+v", res)
	}
	pv := map[string]string{"id": fmt.Sprint(r.room)}
	code, body := adminPost(t, "/admin/rooms/{id}/blocks", pv, asEditor, blockBody(r.at(13, 30), r.at(14, 30), "Repair"))
	if code != http.StatusConflict || body["error"] != "A booking is in that time." {
		t.Errorf("block over a booking: %d %v", code, body)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_room_blocks`); n != 0 {
		t.Errorf("%d blocks written", n)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/blocks", map[string]string{"id": "9999"}, asEditor, blockBody(r.at(9, 0), r.at(10, 0), "")); code != http.StatusNotFound {
		t.Errorf("unknown room: %d, want 404", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/blocks", pv, asEditor, blockBody(r.at(10, 0), r.at(9, 0), "")); code != http.StatusBadRequest {
		t.Errorf("end before start: %d, want 400", code)
	}
}

func TestRoomBlockAddDeleteAndHold(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	pv := map[string]string{"id": fmt.Sprint(r.room)}
	code, body := adminPost(t, "/admin/rooms/{id}/blocks", pv, asEditor, blockBody(r.at(10, 0), r.at(12, 0), "Painting"))
	if code != http.StatusOK || body["id"] == nil {
		t.Fatalf("block: %d %v", code, body)
	}
	// Blocks may overlap blocks.
	if code, _ := adminPost(t, "/admin/rooms/{id}/blocks", pv, asEditor, blockBody(r.at(11, 0), r.at(13, 0), "")); code != http.StatusOK {
		t.Errorf("overlapping block: %d, want 200", code)
	}
	if n := count(t, r.e, `SELECT hold_seq FROM cb_room_hours WHERE room_id = $1`, r.room); n != 2 {
		t.Errorf("hold_seq = %d, want 2", n)
	}
	if res := r.hold(t, c, r.at(10, 30), 60); res.Reason != "taken" {
		t.Errorf("hold in a block: %q, want taken", res.Reason)
	}
	id := fmt.Sprint(body["id"].(float64))
	del := map[string]string{"id": strings.TrimSuffix(id, ".0")}
	if code, _ := adminPost(t, "/admin/room-blocks/{id}/delete", del, asEditor, ""); code != http.StatusOK {
		t.Errorf("delete: %d", code)
	}
	if code, _ := adminPost(t, "/admin/room-blocks/{id}/delete", del, asEditor, ""); code != http.StatusNotFound {
		t.Errorf("delete again: %d, want 404", code)
	}
	// The first block is gone, the second still covers 11:00 to 13:00.
	if res := r.hold(t, c, r.at(10, 0), 60); res.Reason != "ok" {
		t.Errorf("10:00 to 11:00 after the first block went: %q, want ok", res.Reason)
	}
}

// TestRoomHoursSaveRoundTrip: the upsert, the guard bump, the read, a taken entry.
func TestRoomHoursSaveRoundTrip(t *testing.T) {
	r := newRoomRig(t)
	r.e.entries = map[string][]fakeEntry{"space": {{ID: "sp1", Name: "Canal", Slug: "canal"}}}
	seed(t, r.e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Loft', 4)`)
	loft := count(t, r.e, `SELECT max(id) FROM cb_rooms`)
	body := `{"enabled":true,"open_hours":[{"day":1,"opens":"09:00","closes":"17:00"}],"min_minutes":30,"max_minutes":240,"buffer_minutes":10,"lead_minutes":60,"horizon_days":30,"hour_price":3000,"day_price":20000,"entry_id":"sp1"}`
	if code, out := adminPost(t, "/admin/rooms/{id}/hours", map[string]string{"id": fmt.Sprint(loft)}, asOwner, body); code != http.StatusOK {
		t.Fatalf("owner save: %d %v", code, out)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_room_hours WHERE room_id = $1 AND hour_price = 3000 AND day_price = 20000 AND half_day_price IS NULL AND entry_id = 'sp1' AND hold_seq = 0`, loft); n != 1 {
		t.Fatal("row not saved as sent")
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", map[string]string{"id": fmt.Sprint(loft)}, asEditor, strings.Replace(body, `"hour_price":3000`, `"hour_price":100`, 1)); code != http.StatusForbidden {
		t.Errorf("editor price: %d, want 403", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", map[string]string{"id": fmt.Sprint(loft)}, asEditor, strings.Replace(body, `"max_minutes":240`, `"max_minutes":300`, 1)); code != http.StatusOK {
		t.Errorf("editor rule change: %d, want 200", code)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_room_hours WHERE room_id = $1 AND max_minutes = 300 AND hour_price = 3000 AND hold_seq = 1`, loft); n != 1 {
		t.Error("second save did not bump hold_seq or kept no price")
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", map[string]string{"id": fmt.Sprint(r.room)}, asOwner, body); code != http.StatusConflict {
		t.Errorf("entry linked twice: %d, want 409", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/hours", map[string]string{"id": "9999"}, asOwner, body); code != http.StatusNotFound {
		t.Errorf("unknown room: %d, want 404", code)
	}
	code, out := adminGet(t, "/admin/rooms", nil, asEditor, nil)
	rooms, _ := out["rooms"].([]any)
	if code != http.StatusOK || len(rooms) != 2 || !strings.Contains(fmt.Sprint(rooms), "hour_price:3000") || !strings.Contains(fmt.Sprint(rooms), "entry_id:sp1") {
		t.Errorf("get: %d %v", code, out)
	}
}
