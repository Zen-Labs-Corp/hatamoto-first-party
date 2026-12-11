package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestStaffListShowsHoursAsClockTimes(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(call) (string, error) {
		return `{"staff":[{"id":1,"name":"Priya","email":"","role":"Stylist","sort":1,"linked":true,"active":true,"bookable":true,
"hours":[{"weekday":2,"start_minute":540,"end_minute":780},{"weekday":2,"start_minute":810,"end_minute":1080}],
"services":[{"service_id":"s1","name":"Cut","duration_minutes":60,"price_cents":5000,"price_is_own":true,"buffer_after_minutes":15}]}]}`, nil
	}
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		code, body := adminGet(t, "/admin/staff", u, nil)
		if code != http.StatusOK || body["timezone"] != "Europe/Rome" {
			t.Fatalf("%d %v", code, body)
		}
		staff := body["staff"].([]any)
		p := staff[0].(map[string]any)
		hours := p["hours"].([]any)
		if len(hours) != 2 || hours[0].(map[string]any)["start"] != "09:00" || hours[1].(map[string]any)["end"] != "18:00" {
			t.Errorf("hours = %v", hours)
		}
		if sv := p["services"].([]any); len(sv) != 1 || sv[0].(map[string]any)["price_cents"] != 5000.0 ||
			sv[0].(map[string]any)["price_is_own"] != true || sv[0].(map[string]any)["buffer_after_minutes"] != 15.0 {
			t.Errorf("services = %v", sv)
		}
	}
	if code, _ := adminGet(t, "/admin/staff", nil, nil); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	assertGuardWords(t, staffListSQL)
}

func TestOwnerOnlyWritesRefuseEditorAndAnonymous(t *testing.T) {
	h := newFakeHost(t)
	for _, p := range []string{"/admin/staff", "/admin/hours", "/admin/resources"} {
		for _, u := range []*sdk.HTTPUser{asEditor, nil} {
			code, _ := adminPost(t, p, nil, u, `{"op":"save","row":{"id":0,"name":"x","staff_id":1}}`)
			if code != http.StatusForbidden {
				t.Errorf("POST %s as %v = %d, want 403", p, u, code)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused write reached the database: %+v", h.calls)
	}
}

func TestStaffWriteValidation(t *testing.T) {
	h := newFakeHost(t)
	cases := []struct{ name, body string }{
		{"bad json", `{`},
		{"unknown key", `{"op":"save","row":{"name":"Jo","bogus":1}}`},
		{"bad op", `{"op":"move","row":{}}`},
		{"no op", `{"row":{"name":"Jo"}}`},
		{"empty name", `{"op":"save","row":{"id":0,"name":" "}}`},
		{"no name on create", `{"op":"save","row":{"id":0}}`},
		{"long name", `{"op":"save","row":{"id":0,"name":"` + strings.Repeat("a", 121) + `"}}`},
		{"control char", `{"op":"save","row":{"id":0,"name":"a\u0007b"}}`},
		{"bad email", `{"op":"save","row":{"id":0,"name":"Jo","email":"not an email"}}`},
		{"negative id", `{"op":"save","row":{"id":-1,"name":"Jo"}}`},
	}
	for _, c := range cases {
		if code, _ := adminPost(t, "/admin/staff", nil, asOwner, c.body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", c.name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a bad request reached the database: %+v", h.calls)
	}
}

func TestStaffCreateAndUpdate(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":7}`, nil }
	code, body := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"save","row":{"id":0,"name":" Jo ","email":"jo@example.test","bookable":true}}`)
	if code != http.StatusOK || body["id"] != 7.0 {
		t.Fatalf("create: %d %v", code, body)
	}
	c := h.dbCalls()[0]
	if !strings.Contains(c.sql, "INSERT INTO sbk_staff") || c.args[0] != "Jo" || c.args[1] != "jo@example.test" || c.args[2] != true {
		t.Errorf("create call = %+v", c)
	}
	code, _ = adminPost(t, "/admin/staff", nil, asOwner, `{"op":"save","row":{"id":7,"bookable":false}}`)
	u := h.dbCalls()[1]
	if code != http.StatusOK || !strings.Contains(u.sql, "CASE WHEN entry_id IS NULL THEN") || u.args[0] != int64(7) && u.args[0] != 7 || u.args[1] != nil || u.args[3] != false {
		t.Errorf("update: %d %+v", code, u)
	}
	for _, x := range h.dbCalls() {
		assertGuardWords(t, x.sql)
	}
}

func TestStaffUnknownIsNotFound(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":null}`, nil }
	if code, _ := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"save","row":{"id":99,"bookable":true}}`); code != http.StatusNotFound {
		t.Errorf("update unknown = %d", code)
	}
	h.answer = func(call) (string, error) { return `{"found":false,"done":false}`, nil }
	if code, _ := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"delete","row":{"id":99}}`); code != http.StatusNotFound {
		t.Errorf("delete unknown = %d", code)
	}
}

func TestStaffDeleteLinkedPersonIsRefused(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"found":true,"done":false}`, nil }
	code, body := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"delete","row":{"id":3}}`)
	if code != http.StatusBadRequest || body["error"] != "remove their team page to retire them" {
		t.Errorf("%d %v", code, body)
	}
	h.answer = func(call) (string, error) { return `{"found":true,"done":true}`, nil }
	if code, _ := adminPost(t, "/admin/staff", nil, asOwner, `{"op":"delete","row":{"id":4}}`); code != http.StatusOK {
		t.Errorf("delete = %d", code)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(strings.ToUpper(c.sql), "DELETE FROM") {
			t.Error("a person is never deleted")
		}
	}
}

func TestHoursValidation(t *testing.T) {
	h := newFakeHost(t)
	span := func(day int, s, e string) string {
		return `{"weekday":` + string(rune('0'+day)) + `,"start":"` + s + `","end":"` + e + `"}`
	}
	cases := []struct{ name, spans, msg string }{
		{"overlap", span(2, "09:00", "13:00") + "," + span(2, "12:30", "18:00"), "hours overlap on Tuesday"},
		{"weekday 0", span(0, "09:00", "13:00"), "weekday is 1 (Monday) to 7 (Sunday)"},
		{"weekday 8", span(8, "09:00", "13:00"), "weekday is 1 (Monday) to 7 (Sunday)"},
		{"not a multiple of 5", span(1, "09:03", "13:00"), "times are HH:MM in steps of 5 minutes"},
		{"start 24:00", span(1, "24:00", "24:00"), "times are HH:MM in steps of 5 minutes"},
		{"end before start", span(1, "13:00", "09:00"), "each span ends after it starts"},
		{"empty span", span(1, "09:00", "09:00"), "each span ends after it starts"},
	}
	for _, c := range cases {
		code, body := adminPost(t, "/admin/hours", nil, asOwner, `{"op":"save","row":{"staff_id":1,"hours":[`+c.spans+`]}}`)
		if code != http.StatusBadRequest || body["error"] != c.msg {
			t.Errorf("%s: %d %v, want 400 %q", c.name, code, body["error"], c.msg)
		}
	}
	many := strings.Repeat(span(1, "09:00", "10:00")+",", 28) + span(1, "09:00", "10:00")
	if code, _ := adminPost(t, "/admin/hours", nil, asOwner, `{"op":"save","row":{"staff_id":1,"hours":[`+many+`]}}`); code != http.StatusBadRequest {
		t.Errorf("29 spans = %d", code)
	}
	if code, _ := adminPost(t, "/admin/hours", nil, asOwner, `{"op":"save","row":{"hours":[]}}`); code != http.StatusBadRequest {
		t.Errorf("no staff = %d", code)
	}
	if len(h.calls) != 0 {
		t.Errorf("a bad request reached the database: %+v", h.calls)
	}
}

func TestHoursSaveReplacesTheWeek(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"staff_ok":true}`, nil }
	body := `{"op":"save","row":{"staff_id":1,"hours":[{"weekday":2,"start":"09:00","end":"13:00"},{"weekday":2,"start":"13:30","end":"24:00"}]}}`
	if code, _ := adminPost(t, "/admin/hours", nil, asOwner, body); code != http.StatusOK {
		t.Fatal(code)
	}
	c := h.dbCalls()
	if len(c) != 1 {
		t.Fatalf("calls = %+v", c)
	}
	if want := `[{"end_minute":780,"start_minute":540,"weekday":2},{"end_minute":1440,"start_minute":810,"weekday":2}]`; c[0].args[1] != want {
		t.Errorf("rows = %v, want %s", c[0].args[1], want)
	}
	for _, w := range []string{"sbk_hours_key", "NOT EXISTS", "WHERE EXISTS (SELECT 1 FROM sbk_staff"} {
		if !strings.Contains(c[0].sql, w) {
			t.Errorf("SQL lacks %q", w)
		}
	}
	assertGuardWords(t, c[0].sql)
	// delete clears the week with an empty list.
	if code, _ := adminPost(t, "/admin/hours", nil, asOwner, `{"op":"delete","row":{"staff_id":1}}`); code != http.StatusOK {
		t.Fatal(code)
	}
	if got := h.dbCalls()[1].args[1]; got != "[]" {
		t.Errorf("delete rows = %v, want []", got)
	}
}

func TestHoursUnknownStaffIsNotFound(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"staff_ok":false}`, nil }
	if code, _ := adminPost(t, "/admin/hours", nil, asOwner, `{"op":"save","row":{"staff_id":42,"hours":[]}}`); code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", code)
	}
}
