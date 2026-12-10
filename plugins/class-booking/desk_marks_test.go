package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestMarksSQLGuardWords(t *testing.T) {
	assertGuardWords(t, checkinSQL)
	assertGuardWords(t, noshowSQL)
}

func TestCheckinBadID(t *testing.T) {
	newFakeHost(t)
	for _, route := range []string{"/admin/bookings/{id}/checkin", "/admin/bookings/{id}/noshow"} {
		for _, id := range []string{"0", "-1", "x", "9007199254740993"} {
			if code, _ := adminPost(t, route, map[string]string{"id": id}, asEditor, "{}"); code != http.StatusBadRequest {
				t.Errorf("%s id %s: %d, want 400", route, id, code)
			}
		}
		if code, _ := adminPost(t, route, map[string]string{"id": "1"}, asEditor, `{"x":1}`); code != http.StatusBadRequest {
			t.Errorf("%s with a body key: %d, want 400", route, code)
		}
	}
}

func TestDeskMark(t *testing.T) {
	for _, c := range []struct {
		res     markResult
		code    int
		already bool
	}{
		{markResult{Done: true, Found: true, Status: "attended"}, 200, false},
		{markResult{Found: true, Status: "attended"}, 200, true},
		{markResult{Found: true, Status: "cancelled"}, 409, false},
		{markResult{}, 404, false},
	} {
		res := deskMark(c.res, "attended", "no")
		if res.Status != c.code || (c.already != (res.Body != "" && strings.Contains(res.Body, `"already":true`))) {
			t.Errorf("%+v: %d %s", c.res, res.Status, res.Body)
		}
	}
}
