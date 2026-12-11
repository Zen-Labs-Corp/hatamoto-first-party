package main

import (
	"net/http"
	"strings"
	"testing"
)

func blockJSON(kind string, id int, start, end string) string {
	return `{"op":"save","row":{"owner_kind":"` + kind + `","owner_id":` + itoa(int64(id)) + `,"date":"2027-01-15","start":"` +
		start + `","end":"` + end + `","note":"x"}}`
}

func TestPGBlockA4(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	post := func(path, body string) (int, map[string]any) { return adminPost(t, path, nil, asOwner, body) }
	if code, _ := post("/admin/bookings", phoneJSON("cut", 1, 0, "10:00", "Ana", "")); code != http.StatusOK {
		t.Fatalf("booking = %d", code)
	}
	code, body := post("/admin/blocks", blockJSON("staff", 1, "14:00", "15:00"))
	if code != http.StatusOK {
		t.Fatalf("block = %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE block_id = $1 AND expires_at IS NULL`, id); n != 12 {
		t.Errorf("%d block cells, want 12", n)
	}
	code, body = post("/admin/blocks", blockJSON("staff", 1, "10:30", "11:30"))
	if code != http.StatusConflict || !strings.Contains(body["error"].(string), "booking 10:00-11:00 (Ana)") {
		t.Errorf("block over a booking = %d %v", code, body)
	}
	if code, _ := post("/admin/bookings", phoneJSON("cut", 1, 0, "14:30", "Bo", "")); code != http.StatusConflict {
		t.Errorf("booking in a block = %d, want 409", code)
	}
	if code, _ := post("/admin/blocks", blockJSON("staff", 9, "08:00", "09:00")); code != http.StatusNotFound {
		t.Errorf("unknown owner = %d", code)
	}
	if code, _ := post("/admin/blocks", blockJSON("resource", 1, "14:00", "15:00")); code != http.StatusOK {
		t.Errorf("room block = %d", code)
	}
	if code, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": itoa(id)}, asEditor, ""); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE block_id = $1`, id); n != 0 {
		t.Errorf("%d cells left after delete", n)
	}
	if code, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": itoa(id)}, asEditor, ""); code != http.StatusNotFound {
		t.Errorf("second delete = %d", code)
	}
	if code, _ := post("/admin/bookings", phoneJSON("cut", 1, 0, "14:30", "Bo", "")); code != http.StatusOK {
		t.Errorf("booking after the block is gone = %d", code)
	}
}

func TestPGTimeOff31Days(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	post := func(body string) (int, map[string]any) { return adminPost(t, "/admin/time-off", nil, asEditor, body) }
	code, body := post(`{"op":"save","row":{"staff_id":1,"first_day":"2027-01-10","last_day":"2027-02-09","note":"Away"}}`)
	if code != http.StatusOK {
		t.Fatalf("31 days = %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE time_off_id = $1 AND expires_at IS NULL`, id); n != 8928 {
		t.Errorf("%d cells, want 8928", n)
	}
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("cut", 1, 0, "10:00", "Ana", "")); code != http.StatusConflict {
		t.Errorf("booking in time off = %d, want 409", code)
	}
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("cut", 2, 0, "10:00", "Ana", "")); code != http.StatusOK {
		t.Errorf("another person = %d", code)
	}
	if code, _ := post(`{"op":"save","row":{"staff_id":1,"first_day":"2027-02-09","last_day":"2027-02-10"}}`); code != http.StatusConflict {
		t.Errorf("overlapping time off = %d, want 409", code)
	}
	code, body = adminGet(t, "/admin/time-off", asEditor, map[string][]string{"staff_id": {"1"}})
	rows, _ := body["time_off"].([]any)
	if code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	if len(rows) != 1 || rows[0].(map[string]any)["first_day"] != "2027-01-10" || rows[0].(map[string]any)["last_day"] != "2027-02-09" {
		t.Errorf("list = %v", rows)
	}
	if code, _ := post(`{"op":"delete","row":{"id":` + itoa(id) + `}}`); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE time_off_id IS NOT NULL`) + count(t, e, `SELECT count(*) FROM sbk_time_off`); n != 0 {
		t.Errorf("%d rows left after delete", n)
	}
	if code, _ := post(`{"op":"delete","row":{"id":` + itoa(id) + `}}`); code != http.StatusNotFound {
		t.Errorf("second delete = %d", code)
	}
}

func TestPGTimeOffAcrossClockChange(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"Europe/Rome"}`
	seedSalon(t, e)
	code, body := adminPost(t, "/admin/time-off", nil, asOwner, `{"op":"save","row":{"staff_id":1,"first_day":"2027-03-28","last_day":"2027-03-28"}}`)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE time_off_id IS NOT NULL`); n != 23*12 {
		t.Errorf("%d cells, want %d (a 23 hour day)", n, 23*12)
	}
}
