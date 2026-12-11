package main

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/sdk"
)

// seedSalon adds Priya (1) and Mia (2), Room 1 (1), a 60 minute service
// "cut" and a 60 minute service "colour" with a 15 minute buffer.
func seedSalon(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `INSERT INTO sbk_staff (name) VALUES ('Priya'), ('Mia')`)
	seed(t, e, `INSERT INTO sbk_resources (name) VALUES ('Room 1')`)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes) VALUES ('cut', 'Cut', 60)`)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes, buffer_after_minutes) VALUES ('colour', 'Colour', 60, 15)`)
}

func phoneJSON(service string, staff, room int, start, name, email string) string {
	return `{"op":"save","row":{"date":"2027-01-15","start":"` + start + `","service_id":"` + service + `","staff_id":` +
		itoa(int64(staff)) + `,"resource_id":` + itoa(int64(room)) + `,"name":"` + name + `","email":"` + email + `"}}`
}

func TestPGPhoneA4(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	book := func(body string) int {
		code, _ := adminPost(t, "/admin/bookings", nil, asOwner, body)
		return code
	}
	if code := book(phoneJSON("cut", 1, 1, "10:00", "Ana", "ana@example.test")); code != http.StatusOK {
		t.Fatalf("Priya + Room 1 at 10:00 = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = 1`); n != 24 {
		t.Errorf("%d cells, want 24 (12 person + 12 room)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE source = 'phone' AND staff_id = 1 AND payment_mode = 'none'
      AND status = 'confirmed' AND cells_wanted = 24 AND cells_taken = 24 AND starts_at = '2027-01-15T10:00:00Z'`); n != 1 {
		t.Error("booking row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_booking_items WHERE kind = 'service' AND position = 1 AND service_id = 'cut' AND resource_id = 1`); n != 1 {
		t.Error("item row is not as expected")
	}
	code, body := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("cut", 1, 1, "10:30", "Bo", ""))
	msg, _ := body["error"].(string)
	if code != http.StatusConflict || strings.Count(msg, "booking ") != 1 || !strings.Contains(msg, "booking 10:00-") || !strings.Contains(msg, "(Ana)") {
		t.Errorf("Priya at 10:30 = %d %q, want 409 naming the booking in the way once", code, msg)
	}
	if code := book(phoneJSON("cut", 2, 1, "10:30", "Bo", "")); code != http.StatusConflict {
		t.Errorf("Mia + Room 1 at 10:30 = %d, want 409 (room busy)", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients`) + count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 2 {
		t.Errorf("a refused booking left rows behind (%d)", n)
	}
	if code := book(phoneJSON("cut", 2, 0, "10:30", "Bo", "")); code != http.StatusOK {
		t.Errorf("Mia without a room at 10:30 = %d", code)
	}
	if code := book(phoneJSON("cut", 1, 0, "11:00", "Cy", "")); code != http.StatusOK {
		t.Errorf("Priya right after at 11:00 = %d", code)
	}
	// The buffer: 14:00 colour holds Priya until 15:15.
	if code := book(phoneJSON("colour", 1, 0, "14:00", "Di", "")); code != http.StatusOK {
		t.Fatalf("colour = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = 4`); n != 15 {
		t.Errorf("%d cells, want 15 (60 minutes + 15 buffer)", n)
	}
	if code := book(phoneJSON("cut", 1, 0, "15:00", "Ed", "")); code != http.StatusConflict {
		t.Errorf("inside the buffer = %d, want 409", code)
	}
	if code := book(phoneJSON("cut", 1, 0, "15:15", "Ed", "")); code != http.StatusOK {
		t.Errorf("after the buffer = %d", code)
	}
	if code := book(phoneJSON("cut", 1, 0, "12:00", "Ana", "ANA@example.test")); code != http.StatusOK {
		t.Fatal("repeat client")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE lower(email) = 'ana@example.test'`); n != 1 {
		t.Errorf("%d client rows for one email", n)
	}
	if code := book(phoneJSON("nope", 1, 0, "16:30", "Fy", "")); code != http.StatusNotFound {
		t.Errorf("unknown service = %d", code)
	}
}

func TestPGPhoneServiceRules(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `INSERT INTO sbk_resources (name) VALUES ('Room 2')`)
	seed(t, e, `INSERT INTO sbk_staff_services (staff_id, service_id, duration_minutes, price_cents) VALUES (1, 'cut', 30, 4500)`)
	seed(t, e, `INSERT INTO sbk_service_resources (service_id, resource_id) VALUES ('cut', 2)`)
	book := func(body string) int {
		code, _ := adminPost(t, "/admin/bookings", nil, asOwner, body)
		return code
	}
	if code := book(phoneJSON("cut", 2, 2, "09:00", "A", "")); code != http.StatusBadRequest {
		t.Errorf("a person who does not do it = %d", code)
	}
	if code := book(phoneJSON("cut", 1, 0, "09:00", "A", "")); code != http.StatusBadRequest {
		t.Errorf("room needed = %d", code)
	}
	if code := book(phoneJSON("cut", 1, 1, "09:00", "A", "")); code != http.StatusBadRequest {
		t.Errorf("room not of the service = %d", code)
	}
	if code := book(phoneJSON("cut", 1, 2, "09:00", "A", "")); code != http.StatusOK {
		t.Fatalf("good booking = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE total_cents = 4500 AND ends_at = '2027-01-15T09:30:00Z' AND cells_wanted = 12`); n != 1 {
		t.Error("the person's duration and price are not used")
	}
}

func TestPGPhoneRace(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := serve(sdk.HTTPRequest{Method: http.MethodPost, Path: "/admin/bookings", Pattern: "/admin/bookings", User: asOwner,
				Body: phoneJSON("cut", 1, 1, "10:00", "Ana"+itoa(int64(i)), "ana@example.test")})
			if err != nil {
				t.Error(err)
				return
			}
			codes[i] = res.Status
		}()
	}
	wg.Wait()
	ok, taken := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
			taken++
		}
	}
	if ok != 1 || taken != 7 {
		t.Fatalf("codes = %v, want one 200 and seven 409", codes)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells`); n != 24 {
		t.Errorf("%d cells, want 24", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients`); n != 1 {
		t.Errorf("%d clients, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 1 {
		t.Errorf("%d bookings, want 1", n)
	}
}

func TestPGPhoneHeldCells(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	// A lapsed hold cell is taken over; a live one refuses.
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, hold_id, expires_at)
      VALUES ('staff', 1, '2027-01-15T10:00:00Z', 5, now() - interval '1 minute'),
             ('staff', 1, '2027-01-15T12:00:00Z', 6, now() + interval '10 minutes')`)
	book := func(start string) int {
		code, _ := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("cut", 1, 0, start, "A", ""))
		return code
	}
	if code := book("10:00"); code != http.StatusOK {
		t.Fatalf("over a lapsed hold = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_id = 1 AND booking_id IS NOT NULL AND hold_id IS NULL AND expires_at IS NULL`); n != 12 {
		t.Errorf("%d booking cells, want 12", n)
	}
	if code := book("12:00"); code != http.StatusConflict {
		t.Errorf("over a live hold = %d, want 409", code)
	}
}

func TestPGStaffListServiceFields(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `UPDATE sbk_services SET price_from_cents = 6800 WHERE service_id = 'colour'`)
	seed(t, e, `INSERT INTO sbk_staff_services (staff_id, service_id, price_cents) VALUES (1, 'colour', NULL), (1, 'cut', 6400)`)
	code, body := adminGet(t, "/admin/staff", asOwner, nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d %v", code, body)
	}
	got := map[string]map[string]any{}
	for _, p := range body["staff"].([]any) {
		if p.(map[string]any)["name"] != "Priya" {
			continue
		}
		for _, sv := range p.(map[string]any)["services"].([]any) {
			m := sv.(map[string]any)
			got[m["service_id"].(string)] = m
		}
	}
	if c := got["colour"]; c["price_cents"] != 6800.0 || c["price_is_own"] != false || c["buffer_after_minutes"] != 15.0 {
		t.Errorf("colour = %v", c)
	}
	if c := got["cut"]; c["price_cents"] != 6400.0 || c["price_is_own"] != true || c["buffer_after_minutes"] != 0.0 {
		t.Errorf("cut = %v", c)
	}
}
