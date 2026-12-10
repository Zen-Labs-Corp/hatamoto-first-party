package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const goodOneOff = `{"class_id":"c1","instructor_id":"i1","room_id":1,"date":"2027-02-01","start":"18:30","minutes":60}`

func TestOneOff(t *testing.T) {
	h := ruleHost(t)
	h.settings = `{"timezone":"Europe/Berlin"}`
	h.answer = func(c call) (string, error) { return `{"id":4}`, nil }
	code, body := adminPost(t, "/admin/sessions", nil, asEditor, goodOneOff)
	if code != http.StatusOK || body["id"] != 4.0 {
		t.Fatalf("%d %v", code, body)
	}
	// 18:30 in Berlin in February is 17:30 UTC, for 60 minutes.
	a := h.calls[0].args
	if a[5] != "2027-02-01T17:30:00Z" || a[6] != "2027-02-01T18:30:00Z" || a[1] != "Vinyasa" || a[3] != "Ann" || a[7] != nil {
		t.Errorf("args = %v", a)
	}
	if code, _ := adminPost(t, "/admin/sessions", nil, asViewer, goodOneOff); code != http.StatusForbidden {
		t.Errorf("viewer: %d", code)
	}
}

func TestOneOffRefusals(t *testing.T) {
	ruleHost(t)
	with := func(from, to string) string { return strings.Replace(goodOneOff, from, to, 1) }
	for name, body := range map[string]string{
		"unknown key":     with(`"minutes"`, `"x":1,"minutes"`),
		"no class":        with(`"c1"`, `""`),
		"unknown class":   with(`"c1"`, `"nope"`),
		"unknown teacher": with(`"i1"`, `"nope"`),
		"no room":         with(`"room_id":1`, `"room_id":0`),
		"bad date":        with(`2027-02-01`, `1.2.2027`),
		"bad time":        with(`18:30`, `6pm`),
		"short":           with(`"minutes":60`, `"minutes":1`),
		"capacity":        with(`"minutes":60`, `"minutes":60,"capacity":501`),
	} {
		if code, _ := adminPost(t, "/admin/sessions", nil, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
}

func TestOneOffUnknownRoom(t *testing.T) {
	h := ruleHost(t)
	h.answer = func(c call) (string, error) { return `{"id":null}`, nil }
	if code, _ := adminPost(t, "/admin/sessions", nil, asEditor, goodOneOff); code != http.StatusBadRequest {
		t.Errorf("unknown room: %d, want 400", code)
	}
}

func TestSessionChange(t *testing.T) {
	h := newFakeHost(t)
	id := map[string]string{"id": "3"}
	body := `{"date":"2027-02-02","start":"09:00","minutes":50,"room_id":2}`
	cases := []struct {
		cell string
		want int
	}{
		{`{"changed":true,"bookings":2,"session_exists":true,"room_exists":true}`, http.StatusOK},
		{`{"changed":false,"bookings":0,"session_exists":true,"room_exists":true}`, http.StatusConflict},
		{`{"changed":false,"bookings":0,"session_exists":false,"room_exists":true}`, http.StatusNotFound},
		{`{"changed":false,"bookings":0,"session_exists":true,"room_exists":false}`, http.StatusBadRequest},
	}
	for _, c := range cases {
		h.answer = func(call) (string, error) { return c.cell, nil }
		if code, _ := adminPost(t, "/admin/sessions/{id}", id, asEditor, body); code != c.want {
			t.Errorf("%s: %d, want %d", c.cell, code, c.want)
		}
	}
	// One statement does it all: the session, its bookings and the audit.
	if n := len(h.calls); n != len(cases) {
		t.Errorf("%d calls for %d changes", n, len(cases))
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}", id, asViewer, body); code != http.StatusForbidden {
		t.Errorf("viewer: %d", code)
	}
	for name, b := range map[string]string{
		"unknown key": strings.Replace(body, `"minutes"`, `"x":1,"minutes"`, 1),
		"bad date":    strings.Replace(body, `2027-02-02`, `tomorrow`, 1),
		"bad time":    strings.Replace(body, `09:00`, `9`, 1),
		"no length":   strings.Replace(body, `"minutes":50`, `"minutes":0`, 1),
		"no room":     strings.Replace(body, `"room_id":2`, `"room_id":0`, 1),
	} {
		if code, _ := adminPost(t, "/admin/sessions/{id}", id, asEditor, b); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}", map[string]string{"id": "x"}, asEditor, body); code != http.StatusBadRequest {
		t.Errorf("bad id: %d, want 400", code)
	}
}

func TestSessionCover(t *testing.T) {
	h := ruleHost(t)
	h.answer = func(call) (string, error) { return `{"changed":true,"session_exists":true}`, nil }
	id := map[string]string{"id": "3"}
	if code, _ := adminPost(t, "/admin/sessions/{id}/cover", id, asEditor, `{"instructor_id":"i1"}`); code != http.StatusOK {
		t.Errorf("cover: %d", code)
	}
	if a := h.calls[0].args; a[1] != "i1" || a[2] != "Ann" {
		t.Errorf("args = %v", a)
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}/cover", id, asEditor, `{"instructor_id":""}`); code != http.StatusOK {
		t.Errorf("no instructor: %d", code)
	}
	for name, b := range map[string]string{"unknown": `{"instructor_id":"nope"}`, "a class": `{"instructor_id":"c1"}`, "extra key": `{"instructor_id":"i1","x":1}`} {
		if code, _ := adminPost(t, "/admin/sessions/{id}/cover", id, asEditor, b); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	h.answer = func(call) (string, error) { return `{"changed":false,"session_exists":true}`, nil }
	if code, _ := adminPost(t, "/admin/sessions/{id}/cover", id, asEditor, `{"instructor_id":"i1"}`); code != http.StatusConflict {
		t.Errorf("cancelled session: %d, want 409", code)
	}
	h.answer = func(call) (string, error) { return `{"changed":false,"session_exists":false}`, nil }
	if code, _ := adminPost(t, "/admin/sessions/{id}/cover", id, asEditor, `{"instructor_id":"i1"}`); code != http.StatusNotFound {
		t.Errorf("unknown session: %d, want 404", code)
	}
}

func TestSessionGet(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Berlin"}`
	h.answer = func(call) (string, error) {
		return `{"id":3,"rule_id":null,"class_id":"c1","class_name":"Vinyasa","instructor_id":null,"instructor_name":"","room_id":1,"room_name":"Studio A",` +
			`"starts_at":"2027-02-01T17:30:00+00:00","ends_at":"2027-02-01T18:30:00+00:00","capacity":12,"status":"scheduled","detached":true,` +
			`"rule_changed":false,"class_missing":false,"instructor_missing":false,"booked":2,"waitlist":1}`, nil
	}
	code, body := adminGet(t, "/admin/sessions/{id}", map[string]string{"id": "3"}, asEditor, nil)
	s, _ := body["session"].(map[string]any)
	if code != http.StatusOK || s["date"] != "2027-02-01" || s["start"] != "18:30" || s["end"] != "19:30" || s["booked"] != 2.0 || s["waitlist"] != 1.0 || s["room_name"] != "Studio A" {
		t.Errorf("%d %v", code, body)
	}
	for k := range s {
		if strings.Contains(k, "email") || strings.Contains(k, "customer") {
			t.Errorf("detail carries %q", k)
		}
	}
	h.answer = func(call) (string, error) { return `null`, nil }
	if code, _ := adminGet(t, "/admin/sessions/{id}", map[string]string{"id": "3"}, asEditor, nil); code != http.StatusNotFound {
		t.Errorf("unknown session: %d, want 404", code)
	}
	if code, _ := adminGet(t, "/admin/sessions/{id}", map[string]string{"id": "0"}, asEditor, nil); code != http.StatusBadRequest {
		t.Errorf("bad id: %d, want 400", code)
	}
}

func TestLocalTime(t *testing.T) {
	loc := berlin(t)
	got, ok := localTime("2027-07-01", "07:00", loc)
	if !ok || !got.Equal(time.Date(2027, 7, 1, 5, 0, 0, 0, time.UTC)) {
		t.Errorf("summer 07:00 Berlin = %v", got)
	}
	for _, bad := range [][2]string{{"2027-13-01", "07:00"}, {"2027-07-01", "7:00"}, {"2027-07-01", "25:00"}, {"", ""}} {
		if _, ok := localTime(bad[0], bad[1], loc); ok {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestSessionSQLUsesNoLaterLaneTables(t *testing.T) {
	for _, q := range []string{oneOffSQL, sessionDetailSQL, changeSQL, coverSQL} {
		assertGuardWords(t, q)
		for _, banned := range []string{"cb_credits", "cb_mail_queue", "cancelled_by_studio"} {
			if strings.Contains(q, banned) {
				t.Errorf("a session statement touches %s: that is the pay lane's", banned)
			}
		}
	}
}

// TestWritesRefuseWithoutSettings: a write that turns local time into UTC
// answers 503 when the settings cannot be read, instead of assuming UTC, and
// writes nothing.
func TestWritesRefuseWithoutSettings(t *testing.T) {
	h := ruleHost(t)
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "settings down"}
	posts := []struct {
		pattern string
		pv      map[string]string
		body    string
	}{
		{"/admin/sessions", nil, goodOneOff},
		{"/admin/sessions/{id}", map[string]string{"id": "3"}, `{"date":"2027-02-02","start":"09:00","minutes":50,"room_id":2}`},
		{"/admin/rules", nil, goodRule},
	}
	for _, p := range posts {
		code, out := adminPost(t, p.pattern, p.pv, asEditor, p.body)
		if code != http.StatusServiceUnavailable || strings.Contains(fmt.Sprint(out), "settings down") {
			t.Errorf("%s: %d %v, want 503 without the error text", p.pattern, code, out)
		}
	}
	for _, c := range h.calls {
		t.Errorf("a write reached the database: %.60s", c.sql)
	}
	// A read screen keeps working on the default zone.
	if code, _ := adminGet(t, "/admin/timetable", nil, asEditor, nil); code != http.StatusOK {
		t.Errorf("timetable: %d, want 200", code)
	}
}
