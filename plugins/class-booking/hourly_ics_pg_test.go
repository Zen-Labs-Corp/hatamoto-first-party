package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestRoomICS(t *testing.T) {
	m := newRoomMailRig(t)
	m.e.settings = `{"timezone":"UTC","studio_name":"Sample Studio"}`
	m.e.entries = map[string][]fakeEntry{
		"space":    {{ID: "space-canal", Name: "Canal Room", Slug: "canal", Attributes: map[string]any{"capacity": 6, "location": "loc-main"}}},
		"location": {{ID: "loc-main", Name: "Main House", Attributes: map[string]any{"address": "1 Canal Street, Sampletown"}}},
	}
	seed(t, m.e, `UPDATE cb_room_hours SET entry_id = 'space-canal' WHERE room_id = $1`, m.room)
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	get := func(tok string) (int, map[string]string, string) {
		res, err := serve(publicReq("GET", "/ics/{token}", map[string]string{"token": tok}, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		return res.Status, res.Headers, res.Body
	}
	code, h, body := get(signID(key, "ics", m.booking))
	if code != http.StatusOK || h["Content-Type"] != "text/calendar; charset=utf-8" || h["Cache-Control"] != "private, no-store" ||
		h["Content-Disposition"] != `attachment; filename="room-`+itoa(int(m.booking))+`.ics"` {
		t.Fatalf("%d %v", code, h)
	}
	for _, want := range []string{"SUMMARY:Canal Room\r\n", "DTSTART:" + m.at(10, 0).Format(icsUTC) + "\r\n", "DTEND:" + m.at(12, 0).Format(icsUTC) + "\r\n",
		"LOCATION:1 Canal Street\\, Sampletown\r\n", "STATUS:CONFIRMED", "UID:cb-" + itoa(int(m.booking)) + "@class-booking"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
	for _, bad := range []string{"4711", "Door code", "DESCRIPTION", "Sample Studio"} {
		if strings.Contains(body, bad) {
			t.Errorf("file carries %q:\n%s", bad, body)
		}
	}
	// A host error on the entries leaves the file without a location.
	m.e.entries = nil
	if code, _, body = get(signID(key, "ics", m.booking)); code != http.StatusOK || strings.Contains(body, "LOCATION") || !strings.Contains(body, "SUMMARY:Canal Room") {
		t.Errorf("without entries: %d\n%s", code, body)
	}
	// A cancelled room booking says so, and a bad token fails closed.
	seed(t, m.e, `UPDATE cb_bookings SET status = 'cancelled' WHERE id = $1`, m.booking)
	if _, _, body = get(signID(key, "ics", m.booking)); !strings.Contains(body, "STATUS:CANCELLED") {
		t.Errorf("cancelled:\n%s", body)
	}
	if code, _, _ = get("x"); code != http.StatusNotFound {
		t.Errorf("bad token: %d", code)
	}
}
