package main

import (
	"net/http"
	"strings"
	"testing"
)

const timeOffBody = `{"op":"save","row":{"staff_id":1,"first_day":"2027-03-27","last_day":"2027-03-29","note":"Holiday"}}`

func TestTimeOffWriteValidation(t *testing.T) {
	h := newFakeHost(t)
	with := func(from, to string) string { return strings.Replace(timeOffBody, from, to, 1) }
	cases := []struct{ name, body, msg string }{
		{"bad op", `{"op":"x","row":{}}`, "op is save or delete"},
		{"id on save", with(`"staff_id":1`, `"id":5,"staff_id":1`), "delete the entry and add it again to change it"},
		{"staff", with(`"staff_id":1`, `"staff_id":0`), "pick a person"},
		{"day", with(`2027-03-27`, `soon`), "days are YYYY-MM-DD"},
		{"order", with(`2027-03-29`, `2027-03-26`), "the last day is not before the first"},
		{"32 days", with(`2027-03-29`, `2027-04-27`), "time off is up to 31 days; add another entry for longer"},
		{"note", with(`Holiday`, strings.Repeat("a", 201)), "the note is up to 200 characters"},
		{"unknown key", with(`"note"`, `"x":1,"note"`), "bad request"},
	}
	for _, c := range cases {
		code, body := adminPost(t, "/admin/time-off", nil, asOwner, c.body)
		if code != http.StatusBadRequest || body["error"] != c.msg {
			t.Errorf("%s: %d %v, want 400 %q", c.name, code, body["error"], c.msg)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a bad request reached the database")
	}
}

func TestTimeOff31DaysIsAllowed(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return blockOK, nil }
	body := strings.Replace(timeOffBody, `2027-03-29`, `2027-04-26`, 1)
	if code, _ := adminPost(t, "/admin/time-off", nil, asOwner, body); code != http.StatusOK {
		t.Errorf("31 days = %d", code)
	}
}

func TestTimeOffSaveAcrossClockChange(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	if code, _ := adminPost(t, "/admin/time-off", nil, nil, timeOffBody); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	h.answer = func(call) (string, error) { return `{"target_ok":true,"id":9,"hits":[]}`, nil }
	code, body := adminPost(t, "/admin/time-off", nil, asEditor, timeOffBody)
	if code != http.StatusOK || body["id"] != 9.0 {
		t.Fatalf("%d %v", code, body)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	// Rome is UTC+1 on 27 Mar and UTC+2 from the 28th: the span is local
	// midnight to local midnight, 71 hours, not 72.
	if c.args[0] != "staff" || c.args[1] != int64(1) || c.args[2] != "2027-03-26T23:00:00Z" || c.args[3] != "2027-03-29T22:00:00Z" ||
		c.args[4] != "Holiday" || c.args[5] != "u-editor" {
		t.Errorf("args = %#v", c.args)
	}
	h.answer = func(call) (string, error) { return `{"target_ok":false,"id":null,"hits":[]}`, nil }
	if code, _ := adminPost(t, "/admin/time-off", nil, asOwner, timeOffBody); code != http.StatusNotFound {
		t.Errorf("unknown person = %d", code)
	}
	h.answer = func(call) (string, error) {
		return `{"target_ok":true,"id":null,"hits":[{"kind":"block","first":"2027-03-27T08:00:00Z","end":"2027-03-27T09:00:00Z"}]}`, nil
	}
	code, body = adminPost(t, "/admin/time-off", nil, asOwner, timeOffBody)
	if code != http.StatusConflict || body["error"] != "in the way: block 09:00-10:00" {
		t.Errorf("%d %v", code, body)
	}
}

func TestTimeOffDelete(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := adminPost(t, "/admin/time-off", nil, asEditor, `{"op":"delete","row":{"id":5}}`); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if !strings.Contains(c.sql, "DELETE FROM sbk_cells WHERE time_off_id") || c.args[0] != int64(5) {
		t.Errorf("call = %+v", c)
	}
}

func TestTimeOffListConvertsToLocalDays(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(call) (string, error) {
		return `[{"id":5,"staff_id":1,"staff_name":"Priya","starts_at":"2027-03-26T23:00:00+00:00","ends_at":"2027-03-29T22:00:00+00:00","note":"Holiday"}]`, nil
	}
	code, body := adminGet(t, "/admin/time-off", asEditor, map[string][]string{"staff_id": {"1"}})
	rows, _ := body["time_off"].([]any)
	if code != http.StatusOK || len(rows) != 1 {
		t.Fatalf("%d %v", code, body)
	}
	row := rows[0].(map[string]any)
	if row["first_day"] != "2027-03-27" || row["last_day"] != "2027-03-29" || row["staff_name"] != "Priya" {
		t.Errorf("row = %v", row)
	}
	if h.dbCalls()[0].args[0] != int64(1) {
		t.Errorf("args = %v", h.dbCalls()[0].args)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
	if code, _ := adminGet(t, "/admin/time-off", asOwner, nil); code != http.StatusOK || h.dbCalls()[1].args[0] != nil {
		t.Error("all staff must pass a nil filter")
	}
	for _, v := range []string{"0", "x", "-1"} {
		if code, _ := adminGet(t, "/admin/time-off", asOwner, map[string][]string{"staff_id": {v}}); code != http.StatusBadRequest {
			t.Errorf("staff_id %q = %d", v, code)
		}
	}
	if code, _ := adminGet(t, "/admin/time-off", nil, nil); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
}
