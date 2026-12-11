package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestResourceListForOwnerAndEditor(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"id":1,"name":"Room 1","kind":"Treatment room","active":true,"sort":0}]`, nil
	}
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		code, body := adminGet(t, "/admin/resources", u, nil)
		if rs, _ := body["resources"].([]any); code != http.StatusOK || len(rs) != 1 {
			t.Errorf("%d %v", code, body)
		}
	}
	if code, _ := adminGet(t, "/admin/resources", nil, nil); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
}

func TestResourceWriteValidation(t *testing.T) {
	h := newFakeHost(t)
	cases := []struct{ name, body string }{
		{"empty name", `{"op":"save","row":{"id":0,"name":" "}}`},
		{"long name", `{"op":"save","row":{"id":0,"name":"` + strings.Repeat("a", 61) + `"}}`},
		{"long kind", `{"op":"save","row":{"id":0,"name":"R","kind":"` + strings.Repeat("a", 61) + `"}}`},
		{"negative sort", `{"op":"save","row":{"id":0,"name":"R","sort":-1}}`},
		{"unknown key", `{"op":"save","row":{"id":0,"name":"R","color":"red"}}`},
		{"bad op", `{"op":"drop","row":{}}`},
		{"negative id", `{"op":"save","row":{"id":-2,"name":"R"}}`},
	}
	for _, c := range cases {
		if code, _ := adminPost(t, "/admin/resources", nil, asOwner, c.body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", c.name, code)
		}
	}
	if code, _ := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"delete","row":{}}`); code != http.StatusNotFound {
		t.Errorf("delete without id = %d", code)
	}
	if len(h.calls) != 0 {
		t.Errorf("a bad request reached the database: %+v", h.calls)
	}
}

func TestResourceSaveAndDelete(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":3}`, nil }
	code, body := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"save","row":{"id":0,"name":"Room 1","kind":"Treatment room","active":true,"sort":2}}`)
	if code != http.StatusOK || body["id"] != 3.0 {
		t.Fatalf("create: %d %v", code, body)
	}
	if c := h.dbCalls()[0]; !strings.Contains(c.sql, "INSERT INTO sbk_resources") || c.args[0] != "Room 1" || c.args[3] != 2 {
		t.Errorf("create call = %+v", c)
	}
	if code, _ := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"save","row":{"id":3,"name":"Room 1b"}}`); code != http.StatusOK {
		t.Fatalf("update = %d", code)
	}
	if c := h.dbCalls()[1]; !strings.Contains(c.sql, "UPDATE sbk_resources SET name") || c.args[2] != nil || c.args[3] != nil {
		t.Errorf("update must keep kind, active and sort when absent: %+v", c)
	}
	if code, _ := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"delete","row":{"id":3}}`); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(strings.ToUpper(c.sql), "DELETE") {
			t.Error("a room is never deleted")
		}
		assertGuardWords(t, c.sql)
	}
	if d := h.dbCalls()[2]; !strings.Contains(d.sql, "SET active = false") {
		t.Errorf("delete call = %+v", d)
	}
}

func TestResourceNameConflictAndUnknown(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: duplicate key value violates unique constraint "sbk_resources_name_key"`}
	}
	code, body := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"save","row":{"id":0,"name":"Room 1"}}`)
	if code != http.StatusConflict || body["error"] != "that name is in use" {
		t.Errorf("%d %v", code, body)
	}
	h.answer = func(call) (string, error) { return `{"id":null}`, nil }
	if code, _ := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"save","row":{"id":9,"name":"Room"}}`); code != http.StatusNotFound {
		t.Errorf("unknown = %d", code)
	}
	h.answer = func(call) (string, error) { return "", errors.New("private detail") }
	code, body = adminPost(t, "/admin/resources", nil, asOwner, `{"op":"save","row":{"id":0,"name":"Room"}}`)
	if code != http.StatusServiceUnavailable || strings.Contains(body["error"].(string), "private") {
		t.Errorf("%d %v", code, body)
	}
}

func TestPGTeamHoursRooms(t *testing.T) {
	e := openPG(t)
	code, body := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"save","row":{"id":0,"name":"Priya","email":"priya@example.test"}}`)
	if code != http.StatusOK {
		t.Fatalf("create staff: %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	week := `{"op":"save","row":{"staff_id":` + itoa(id) + `,"hours":[{"weekday":1,"start":"09:00","end":"13:00"},{"weekday":1,"start":"14:00","end":"18:00"},{"weekday":2,"start":"09:00","end":"17:00"}]}}`
	if code, body := adminPost(t, "/admin/hours", nil, asOwner, week); code != http.StatusOK {
		t.Fatalf("hours: %d %v", code, body)
	}
	// A second save with one span moved, one kept and one gone.
	week = `{"op":"save","row":{"staff_id":` + itoa(id) + `,"hours":[{"weekday":1,"start":"09:00","end":"12:00"},{"weekday":3,"start":"10:00","end":"15:00"}]}}`
	if code, body := adminPost(t, "/admin/hours", nil, asOwner, week); code != http.StatusOK {
		t.Fatalf("hours again: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_hours WHERE staff_id = $1`, id); n != 2 {
		t.Errorf("%d hour rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_hours WHERE staff_id = $1 AND weekday = 1 AND end_minute = 720`, id); n != 1 {
		t.Error("the kept span was not updated")
	}
	code, body = adminGet(t, "/admin/staff", asEditor, nil)
	if code != http.StatusOK || len(body["staff"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, body)
	}
	if code, _ := adminPost(t, "/admin/hours", nil, asOwner, `{"op":"delete","row":{"staff_id":`+itoa(id)+`}}`); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_hours`); n != 0 {
		t.Errorf("%d hour rows after clearing the week", n)
	}
	if code, _ := adminPost(t, "/admin/hours", nil, asOwner, `{"op":"save","row":{"staff_id":999,"hours":[]}}`); code != http.StatusNotFound {
		t.Errorf("unknown person = %d", code)
	}
	if code, _ := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"delete","row":{"id":`+itoa(id)+`}}`); code != http.StatusOK {
		t.Errorf("retire = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_staff WHERE NOT active`); n != 1 {
		t.Error("the person was not deactivated")
	}
	seed(t, e, `INSERT INTO sbk_staff (entry_id, name) VALUES ('t1', 'Linked')`)
	if code, _ := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"delete","row":{"id":`+itoa(id+1)+`}}`); code != http.StatusBadRequest {
		t.Errorf("retire linked = %d", code)
	}
	if code, _ := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"save","row":{"id":`+itoa(id+1)+`,"name":"Renamed","bookable":false}}`); code != http.StatusOK {
		t.Error("update linked failed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_staff WHERE entry_id = 't1' AND name = 'Linked' AND NOT bookable`); n != 1 {
		t.Error("a linked person was renamed or kept bookable")
	}

	if code, _ := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"save","row":{"id":0,"name":"Room 1"}}`); code != http.StatusOK {
		t.Fatal("create room")
	}
	if code, _ := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"save","row":{"id":0,"name":"Room 1"}}`); code != http.StatusConflict {
		t.Errorf("duplicate room name = %d, want 409", code)
	}
	if code, _ := adminPost(t, "/admin/resources", nil, asOwner, `{"op":"delete","row":{"id":1}}`); code != http.StatusOK {
		t.Error("deactivate room")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_resources WHERE NOT active`); n != 1 {
		t.Error("the room was not deactivated")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
