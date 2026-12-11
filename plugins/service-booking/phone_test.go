package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const phoneBody = `{"op":"save","row":{"date":"2027-01-15","start":"10:00","service_id":"svc-cut","staff_id":1,"resource_id":2,
 "name":"Ana Rossi","email":"ana@example.test","phone":"+39 333 0000"}}`

const phoneOK = `{"reason":"","id":7,"ref":"SB-ABCDEF","starts_at":"2027-01-15T09:00:00Z","ends_at":"2027-01-15T10:00:00Z","hits":[]}`

func TestPhoneBookValidation(t *testing.T) {
	h := newFakeHost(t)
	with := func(from, to string) string { return strings.Replace(phoneBody, from, to, 1) }
	cases := []struct{ name, body, msg string }{
		{"missing op", `{"row":{}}`, "op is save or delete"},
		{"delete", `{"op":"delete","row":{}}`, "cancelling a booking comes with the front desk in a later version"},
		{"name", with(`"Ana Rossi"`, `" "`), "the client name is 1 to 200 characters"},
		{"email", with(`ana@example.test`, `not-an-email`), "the email address is not valid"},
		{"phone", with(`+39 333 0000`, strings.Repeat("1", 41)), "the phone number is up to 40 characters"},
		{"service", with(`svc-cut`, `a b`), "pick a service"},
		{"staff", with(`"staff_id":1`, `"staff_id":0`), "pick a person"},
		{"room", with(`"resource_id":2`, `"resource_id":-1`), "pick a room"},
		{"date", with(`2027-01-15`, `15/01/2027`), "the date is YYYY-MM-DD"},
		{"time step", with(`10:00`, `10:03`), "the time is HH:MM in steps of 5 minutes"},
		{"time end of day", with(`10:00`, `24:00`), "the time is HH:MM in steps of 5 minutes"},
		{"unknown key", with(`"phone"`, `"notes":"x","phone"`), "bad request"},
	}
	for _, c := range cases {
		code, body := adminPost(t, "/admin/bookings", nil, asOwner, c.body)
		if code != http.StatusBadRequest || body["error"] != c.msg {
			t.Errorf("%s: %d %v, want 400 %q", c.name, code, body["error"], c.msg)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a bad request reached the database")
	}
}

func TestPhoneBookAccessAndSuccess(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome","currency":"EUR"}`
	h.answer = func(call) (string, error) { return phoneOK, nil }
	if code, _ := adminPost(t, "/admin/bookings", nil, nil, phoneBody); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	code, body := adminPost(t, "/admin/bookings", nil, asEditor, phoneBody)
	if code != http.StatusOK || body["id"] != 7.0 || body["ref"] != "SB-ABCDEF" {
		t.Fatalf("%d %v", code, body)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if !strings.Contains(c.sql, freeCellCond) || !strings.Contains(c.sql, "sbk_cells_owner_cell") {
		t.Error("the statement does not use the free-cell rule")
	}
	if c.args[2] != "2027-01-15T09:00:00Z" {
		t.Errorf("start = %v, want the UTC instant of 10:00 in Rome", c.args[2])
	}
	if c.args[0] != int64(1) || c.args[1] != int64(2) || c.args[3] != "svc-cut" || c.args[8] != "u-editor" || c.args[9] != "EUR" {
		t.Errorf("args = %#v", c.args)
	}
	if ref, _ := c.args[4].(string); len(ref) != 9 || !strings.HasPrefix(ref, "SB-") {
		t.Errorf("ref = %v", c.args[4])
	}
}

func TestPhoneBookNoRoomSendsNull(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return phoneOK, nil }
	body := strings.Replace(phoneBody, `"resource_id":2`, `"resource_id":0`, 1)
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, body); code != http.StatusOK {
		t.Fatal(code)
	}
	if h.dbCalls()[0].args[1] != nil {
		t.Errorf("room arg = %v, want nil", h.dbCalls()[0].args[1])
	}
}

func TestPhoneBookReasons(t *testing.T) {
	h := newFakeHost(t)
	cases := []struct {
		reason string
		code   int
		msg    string
	}{
		{"staff", http.StatusNotFound, "person not found"},
		{"service", http.StatusNotFound, "service not found"},
		{"resource", http.StatusNotFound, "room not found"},
		{"staff_service", http.StatusBadRequest, "that person does not do this service"},
		{"resource_needed", http.StatusBadRequest, "pick one of the service's rooms"},
		{"resource_service", http.StatusBadRequest, "pick one of the service's rooms"},
	}
	for _, c := range cases {
		h.answer = func(call) (string, error) { return `{"reason":"` + c.reason + `","hits":[]}`, nil }
		code, body := adminPost(t, "/admin/bookings", nil, asOwner, phoneBody)
		if code != c.code || body["error"] != c.msg {
			t.Errorf("%s: %d %v", c.reason, code, body)
		}
	}
}

func TestPhoneBookHitsAre409(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(call) (string, error) {
		return `{"reason":"","hits":[{"kind":"booking","first":"2027-01-15T09:00:00+00:00","end":"2027-01-15T10:00:00+00:00"},
 {"kind":"block","first":"2027-01-15T11:00:00Z","end":"2027-01-15T12:00:00Z"}]}`, nil
	}
	code, body := adminPost(t, "/admin/bookings", nil, asOwner, phoneBody)
	if code != http.StatusConflict || body["error"] != "already taken: booking 10:00-11:00; block 12:00-13:00" {
		t.Errorf("%d %v", code, body)
	}
}

func TestPhoneBookHostErrors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: duplicate key value violates unique constraint "sbk_cells_owner_cell"`}
	}
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, phoneBody); code != http.StatusConflict {
		t.Errorf("lost race = %d, want 409", code)
	}
	h.answer = func(call) (string, error) { return "", errors.New("private detail") }
	code, body := adminPost(t, "/admin/bookings", nil, asOwner, phoneBody)
	if code != http.StatusServiceUnavailable || strings.Contains(body["error"].(string), "private") {
		t.Errorf("%d %v", code, body)
	}
}

func TestPhoneBookRetriesRefCollision(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.answer = func(call) (string, error) {
		n++
		if n == 1 {
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: duplicate key value violates unique constraint "sbk_bookings_ref_key"`}
		}
		return phoneOK, nil
	}
	if code, _ := adminPost(t, "/admin/bookings", nil, asOwner, phoneBody); code != http.StatusOK {
		t.Errorf("code = %d", code)
	}
	if a, b := h.dbCalls()[0].args[4], h.dbCalls()[1].args[4]; a == b {
		t.Error("the retry reused the reference")
	}
}

func TestHitsText(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	got := hitsText([]cellHit{{"hold", "2027-01-15T09:00:00Z", "2027-01-15T09:30:00Z", ""}, {"hold", "2027-01-15T09:00:00Z", "2027-01-15T09:30:00Z", ""},
		{"booking", "2027-01-15T09:00:00Z", "2027-01-15T10:00:00Z", "Ana"}, {"time_off", "bad", "bad", ""}}, rome)
	if got != "hold 10:00-10:30; booking 10:00-11:00 (Ana); time_off" {
		t.Errorf("hitsText = %q", got)
	}
	many := make([]cellHit, 25)
	for i := range many {
		many[i] = cellHit{Kind: "block", Label: strings.Repeat("x", i)}
	}
	if n := strings.Count(hitsText(many, time.UTC), ";") + 1; n != maxHits {
		t.Errorf("%d entries, want %d", n, maxHits)
	}
}

func TestBookingRef(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		ref, err := newBookingRef()
		if err != nil || len(ref) != 9 || !strings.HasPrefix(ref, "SB-") || strings.ContainsAny(ref[3:], "01ILO") {
			t.Fatalf("ref = %q, %v", ref, err)
		}
		seen[ref] = true
	}
	if len(seen) < 49 {
		t.Error("references repeat")
	}
}

func TestPhoneBookSQLIsGuardSafe(t *testing.T) {
	assertGuardWords(t, phoneBookSQL)
}
