package main

import (
	"net/http"
	"testing"
	"time"
)

// TestPGToday: only the sessions of the local day, with booked and waitlist counts.
func TestPGToday(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"Pacific/Auckland"}`
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	// 2030-06-15 in Auckland (UTC+12) runs from 06-14 12:00 to 06-15 12:00 UTC.
	in := seedSession(t, e, "c1", 10, time.Date(2030, 6, 14, 22, 0, 0, 0, time.UTC)) // 10:00 on the 15th local
	seedSession(t, e, "c2", 10, time.Date(2030, 6, 15, 13, 0, 0, 0, time.UTC))       // the 16th local
	seedSession(t, e, "c3", 10, time.Date(2030, 6, 14, 11, 0, 0, 0, time.UTC))       // the 14th local
	seedBooking(t, e, in, "booked", "")
	seedBooking(t, e, in, "attended", "")
	seedBooking(t, e, in, "cancelled", "")
	seed(t, e, `INSERT INTO cb_waitlist (session_id, customer_id) SELECT $1, id FROM cb_customers LIMIT 1`, in)

	code, body := adminGet(t, "/admin/today", nil, asEditor, map[string][]string{"day": {"2030-06-15"}})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	list, _ := body["sessions"].([]any)
	if len(list) != 1 {
		t.Fatalf("%d sessions, want 1: %v", len(list), body)
	}
	row, _ := list[0].(map[string]any)
	if row["class_name"] != "Class c1" || row["booked"] != 2.0 || row["waitlist"] != 1.0 || row["room_name"] != "Room A" ||
		row["date"] != "2030-06-15" || row["start"] != "10:00" {
		t.Errorf("row %v", row)
	}
}

// TestPGTodayListsDeskDays: a desk day (a session without a class) is on the
// Front desk of its day, so a space with no classes still has an arrivals list.
func TestPGTodayListsDeskDays(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"Pacific/Auckland"}`
	d := seedDaySession(t, e, 5)
	seed(t, e, `UPDATE cb_sessions SET starts_at = $2::timestamptz, ends_at = $2::timestamptz + interval '10 hours' WHERE id = $1`, d, time.Date(2030, 6, 14, 20, 0, 0, 0, time.UTC))
	seedBooking(t, e, d, "booked", "")
	code, body := adminGet(t, "/admin/today", nil, asEditor, map[string][]string{"day": {"2030-06-15"}})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	list, _ := body["sessions"].([]any)
	if len(list) != 1 {
		t.Fatalf("%d sessions, want the desk day: %v", len(list), body)
	}
	row, _ := list[0].(map[string]any)
	if row["class_name"] != "Desk day" || row["booked"] != 1.0 || row["kind"] != "day" {
		t.Errorf("row %v", row)
	}
}
