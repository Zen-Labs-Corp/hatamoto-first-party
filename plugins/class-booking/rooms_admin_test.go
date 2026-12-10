package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestRoomSave(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"id":7}`, nil }
	for _, u := range []string{"editor", "owner"} {
		user := asEditor
		if u == "owner" {
			user = asOwner
		}
		code, body := adminPost(t, "/admin/rooms", nil, user, `{"id":0,"name":"Studio A","capacity":12,"active":true}`)
		if code != http.StatusOK || body["id"] != 7.0 {
			t.Errorf("%s: %d %v", u, code, body)
		}
	}
	if code, _ := adminPost(t, "/admin/rooms", nil, asViewer, `{"name":"A","capacity":1}`); code != http.StatusForbidden {
		t.Errorf("viewer: %d, want 403", code)
	}
	for name, body := range map[string]string{
		"unknown key":    `{"name":"A","capacity":1,"x":1}`,
		"no name":        `{"name":"","capacity":1}`,
		"control char":   `{"name":"A\u0007","capacity":1}`,
		"name too long":  `{"name":"` + strings.Repeat("a", 81) + `","capacity":1}`,
		"capacity zero":  `{"name":"A","capacity":0}`,
		"capacity big":   `{"name":"A","capacity":501}`,
		"negative id":    `{"id":-1,"name":"A","capacity":1}`,
		"not json":       `nope`,
		"capacity float": `{"name":"A","capacity":1.5}`,
	} {
		if code, _ := adminPost(t, "/admin/rooms", nil, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
}

func TestRoomSaveUnknownID(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"id":null}`, nil }
	if code, _ := adminPost(t, "/admin/rooms", nil, asEditor, `{"id":9,"name":"A","capacity":3}`); code != http.StatusNotFound {
		t.Errorf("unknown id: %d, want 404", code)
	}
}

func TestRoomDelete(t *testing.T) {
	h := newFakeHost(t)
	cases := map[string]int{
		`{"deleted":true,"exists":true}`:   http.StatusOK,
		`{"deleted":false,"exists":true}`:  http.StatusConflict,
		`{"deleted":false,"exists":false}`: http.StatusNotFound,
	}
	for cell, want := range cases {
		h.answer = func(c call) (string, error) { return cell, nil }
		if code, _ := adminPost(t, "/admin/rooms/{id}/delete", map[string]string{"id": "3"}, asEditor, ""); code != want {
			t.Errorf("%s: %d, want %d", cell, code, want)
		}
	}
	for _, id := range []string{"x", "0", "-1", ""} {
		if code, _ := adminPost(t, "/admin/rooms/{id}/delete", map[string]string{"id": id}, asEditor, ""); code != http.StatusBadRequest {
			t.Errorf("id %q: %d, want 400", id, code)
		}
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/delete", map[string]string{"id": "3"}, asViewer, ""); code != http.StatusForbidden {
		t.Errorf("viewer: %d, want 403", code)
	}
}

func TestRoomsGetEmpty(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `[]`, nil }
	code, body := adminGet(t, "/admin/rooms", nil, asEditor, nil)
	if rooms, ok := body["rooms"].([]any); code != http.StatusOK || !ok || len(rooms) != 0 {
		t.Errorf("%d %v", code, body)
	}
}

func TestAdminSQLGuardWords(t *testing.T) {
	for _, q := range []string{roomsSQL, roomDeleteSQL, ruleUpdateSQL, ruleInsertSQL, ruleDeactivateSQL, timetableSQL} {
		assertGuardWords(t, q)
	}
}
