package main

import (
	"net/http"
	"testing"
)

func TestPGDayA4(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	// 2027-01-12 is a Tuesday.
	hours := `{"op":"save","row":{"staff_id":1,"hours":[{"weekday":2,"start":"09:00","end":"13:00"},{"weekday":2,"start":"13:30","end":"18:00"}]}}`
	if code, _ := adminPost(t, "/admin/hours", nil, asOwner, hours); code != http.StatusOK {
		t.Fatal("hours")
	}
	day := func(start string) string {
		return `{"op":"save","row":{"date":"2027-01-12","start":"` + start + `","service_id":"cut","staff_id":1,"resource_id":1,"name":"Ana","email":"ana@example.test","phone":"123"}}`
	}
	code, body := adminPost(t, "/admin/bookings", nil, asOwner, day("10:00"))
	if code != http.StatusOK {
		t.Fatalf("booking = %d %v", code, body)
	}
	id := itoa(int64(body["id"].(float64)))
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, day("10:30")); code != http.StatusConflict {
		t.Fatalf("second booking = %d, want 409", code)
	}
	blk := `{"op":"save","row":{"owner_kind":"staff","owner_id":1,"date":"2027-01-12","start":"14:00","end":"15:00","note":"Lunch"}}`
	if code, _ := adminPost(t, "/admin/blocks", nil, asOwner, blk); code != http.StatusOK {
		t.Fatal("block")
	}
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, hold_id, expires_at)
      VALUES ('staff', 2, '2027-01-12T16:00:00Z', 5, now() + interval '10 minutes')`)

	code, body = adminGet(t, "/admin/day", asEditor, map[string][]string{"date": {"2027-01-12"}})
	if code != http.StatusOK {
		t.Fatalf("day = %d %v", code, body)
	}
	staff := body["staff"].([]any)
	if len(staff) != 2 {
		t.Fatalf("%d staff columns, want 2", len(staff))
	}
	priya := staff[1].(map[string]any) // columns are ordered by name: Mia, Priya
	if priya["name"] != "Priya" || len(priya["hours"].([]any)) != 2 {
		t.Errorf("priya = %v", priya)
	}
	items := priya["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("priya items = %v", items)
	}
	bk, bl := items[0].(map[string]any), items[1].(map[string]any)
	if bk["kind"] != "booking" || bk["start"] != "10:00" || bk["end"] != "11:00" || bk["label"] != "Ana" || bk["detail"] != "Cut · Room 1" {
		t.Errorf("booking item = %v", bk)
	}
	if bl["kind"] != "block" || bl["start"] != "14:00" || bl["end"] != "15:00" || bl["label"] != "Lunch" {
		t.Errorf("block item = %v", bl)
	}
	if mia := staff[0].(map[string]any)["items"].([]any); len(mia) != 1 || mia[0].(map[string]any)["kind"] != "hold" {
		t.Errorf("mia items = %v", mia)
	}
	room := body["resources"].([]any)[0].(map[string]any)["items"].([]any)
	if len(room) != 1 || room[0].(map[string]any)["detail"] != "Cut · Priya" {
		t.Errorf("room items = %v", room)
	}
	if code, body := adminGet(t, "/admin/day", asEditor, map[string][]string{"date": {"2027-01-13"}}); code != http.StatusOK ||
		len(body["staff"].([]any)[0].(map[string]any)["items"].([]any)) != 0 {
		t.Errorf("next day = %d %v", code, body)
	}

	code, body = adminRequestID(t, "editor", id)
	b, _ := body["booking"].(map[string]any)
	if code != http.StatusOK || b["ref"] == "" || b["date"] != "2027-01-12" || b["start"] != "10:00" {
		t.Fatalf("detail = %d %v", code, body)
	}
	if its := b["items"].([]any); len(its) != 1 || its[0].(map[string]any)["kind"] != "service" {
		t.Errorf("items = %v", b["items"])
	}
	if c := b["client"].(map[string]any); c["email"] != "ana@example.test" || c["phone"] != "123" {
		t.Errorf("client = %v", c)
	}
	if code, _ := adminRequestID(t, "owner", "999"); code != http.StatusNotFound {
		t.Errorf("unknown booking = %d", code)
	}

	code, body = adminGet(t, "/admin/me", asEditor, nil)
	if code != http.StatusOK || len(body["staff"].([]any)) != 2 || len(body["services"].([]any)) != 2 {
		t.Errorf("me = %d %v", code, body)
	}
}

// A person or room that is no longer bookable keeps its column on a day where
// it still has a booking, a block or time off, and only on those days.
func TestPGDayKeepsInactiveOwnersWithItems(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	book := `{"op":"save","row":{"date":"2027-01-12","start":"10:00","service_id":"cut","staff_id":1,"resource_id":1,"name":"Ana","email":"ana@example.test","phone":"123"}}`
	if code, body := adminPost(t, "/admin/bookings", nil, asOwner, book); code != http.StatusOK {
		t.Fatalf("booking = %d %v", code, body)
	}
	off := `{"op":"save","row":{"staff_id":2,"first_day":"2027-01-12","last_day":"2027-01-12","note":"Away"}}`
	if code, body := adminPost(t, "/admin/time-off", nil, asOwner, off); code != http.StatusOK {
		t.Fatalf("time off = %d %v", code, body)
	}
	seed(t, e, `UPDATE sbk_staff SET bookable = false WHERE id = 1`)
	seed(t, e, `UPDATE sbk_staff SET active = false WHERE id = 2`)
	seed(t, e, `UPDATE sbk_resources SET active = false`)

	cols := func(date, key string) map[string]map[string]any {
		_, body := adminGet(t, "/admin/day", asEditor, map[string][]string{"date": {date}})
		out := map[string]map[string]any{}
		for _, c := range body[key].([]any) {
			m := c.(map[string]any)
			out[m["name"].(string)] = m
		}
		return out
	}
	staff := cols("2027-01-12", "staff")
	for _, name := range []string{"Priya", "Mia"} {
		c := staff[name]
		if c == nil || c["inactive"] != true || len(c["items"].([]any)) != 1 {
			t.Errorf("%s = %v, want an inactive column with its item", name, c)
		}
	}
	if r := cols("2027-01-12", "resources")["Room 1"]; r == nil || r["inactive"] != true || len(r["items"].([]any)) != 1 {
		t.Errorf("room = %v", r)
	}
	if s := cols("2027-01-13", "staff"); len(s) != 0 {
		t.Errorf("an empty day lists %v", s)
	}
	if r := cols("2027-01-13", "resources"); len(r) != 0 {
		t.Errorf("an empty day lists rooms %v", r)
	}
}

// The day grid and the booking detail show a visit at the address: window,
// postcode and travel on the grid; address and access notes on the detail
// only (ISC-8, ISC-9).
func TestPGDayShowsVisit(t *testing.T) {
	e := visitSalon(t)
	_, id := bookVisit(t, e, "0")
	code, body := adminGet(t, "/admin/day", asEditor, map[string][]string{"date": {"2027-01-15"}})
	if code != http.StatusOK {
		t.Fatalf("day = %d %v", code, body)
	}
	var visit map[string]any
	for _, c := range body["staff"].([]any) {
		for _, it := range c.(map[string]any)["items"].([]any) {
			if m := it.(map[string]any); m["kind"] == "booking" {
				visit = m
			}
		}
	}
	if visit == nil || visit["window"] != "8-12" || visit["postcode"] != "KF1 4RD" || visit["travel_minutes"] != 30.0 {
		t.Fatalf("visit item = %v", visit)
	}
	if _, has := visit["address"]; has {
		t.Error("the day list carries the address")
	}
	code, body = adminRequestID(t, "editor", itoa(id))
	b, _ := body["booking"].(map[string]any)
	if code != http.StatusOK || b["location"] != "at_customer" || b["address"] != "12 Elm Road" || b["postcode"] != "KF1 4RD" ||
		b["access_notes"] != "Side gate" || b["window"] != "8am to 12pm" {
		t.Errorf("detail = %d %v", code, body)
	}
}
