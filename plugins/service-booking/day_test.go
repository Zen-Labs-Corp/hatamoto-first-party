package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDayValidationAndDefaultDate(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"staff":null,"resources":null}`, nil }
	for _, d := range []string{"tomorrow", "2027-13-01", "1999-01-01"} {
		code, body := adminGet(t, "/admin/day", asOwner, map[string][]string{"date": {d}})
		if code != http.StatusBadRequest || body["error"] != "date is YYYY-MM-DD" {
			t.Errorf("%q: %d %v", d, code, body)
		}
	}
	if code, _ := adminGet(t, "/admin/day", nil, nil); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	if len(h.calls) != 0 {
		t.Error("a bad request reached the database")
	}
	h.settings = `{"timezone":"Pacific/Auckland"}`
	code, body := adminGet(t, "/admin/day", asEditor, nil)
	if code != http.StatusOK || body["date"] != "2027-01-02" {
		t.Errorf("default date = %d %v, want 2027-01-02 (the pinned clock is 2027-01-01 12:00Z)", code, body["date"])
	}
	if s, _ := body["staff"].([]any); s == nil || len(s) != 0 {
		t.Errorf("staff = %v, want []", body["staff"])
	}
	if r, _ := body["resources"].([]any); r == nil || len(r) != 0 {
		t.Errorf("resources = %v, want []", body["resources"])
	}
}

func TestDayArgsAndLocalTimes(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(call) (string, error) {
		return `{"staff":[{"id":1,"name":"Priya","hours":[{"start":540,"end":780},{"start":810,"end":1080}],"items":[
  {"kind":"booking","id":7,"starts_at":"2027-01-15T09:00:00+00:00","ends_at":"2027-01-15T10:00:00+00:00","buffer_after_minutes":15,"label":"Ana","detail":"Cut · Room 1","status":"confirmed"},
  {"kind":"block","id":3,"starts_at":"2027-01-15T13:00:00Z","ends_at":"2027-01-15T14:00:00Z","buffer_after_minutes":0,"label":"","detail":"","status":""},
  {"kind":"time_off","id":2,"starts_at":"2027-01-14T23:00:00Z","ends_at":"2027-01-15T23:00:00Z","label":"x"},
  {"kind":"hold","id":9,"starts_at":"2027-01-15T15:00:00Z","ends_at":"2027-01-15T15:30:00Z"},
  {"kind":"booking","id":8,"starts_at":"nope","ends_at":"nope"}]}],
 "resources":[{"id":1,"name":"Room 1","items":[{"kind":"booking","id":7,"starts_at":"2027-01-15T09:00:00Z","ends_at":"2027-01-15T10:00:00Z","label":"Ana","detail":"Cut · Priya"}]}]}`, nil
	}
	code, body := adminGet(t, "/admin/day", asOwner, map[string][]string{"date": {"2027-01-15"}})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if c.args[0] != "2027-01-14T23:00:00Z" || c.args[1] != "2027-01-15T23:00:00Z" || c.args[2] != 5 {
		t.Errorf("args = %#v, want the Rome day 2027-01-15 and weekday 5", c.args)
	}
	p := body["staff"].([]any)[0].(map[string]any)
	hours := p["hours"].([]any)
	if hours[0].(map[string]any)["start"] != "09:00" || hours[1].(map[string]any)["end"] != "18:00" {
		t.Errorf("hours = %v", hours)
	}
	items := p["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("%d items, want 4 (the unreadable one is dropped): %v", len(items), items)
	}
	want := []struct{ kind, start, end, label string }{
		{"booking", "10:00", "11:00", "Ana"}, {"block", "14:00", "15:00", "Blocked"},
		{"time_off", "00:00", "24:00", "Off"}, {"hold", "16:00", "16:30", "Held"},
	}
	for i, w := range want {
		it := items[i].(map[string]any)
		if it["kind"] != w.kind || it["start"] != w.start || it["end"] != w.end || it["label"] != w.label {
			t.Errorf("item %d = %v, want %+v", i, it, w)
		}
	}
	if b := items[0].(map[string]any); b["booking_id"] != 7.0 || b["buffer_after_minutes"] != 15.0 || b["detail"] != "Cut · Room 1" {
		t.Errorf("booking item = %v", b)
	}
	if b := items[1].(map[string]any); b["block_id"] != 3.0 {
		t.Errorf("block item = %v", b)
	}
	room := body["resources"].([]any)[0].(map[string]any)
	if _, has := room["hours"]; has {
		t.Error("a room has no hours")
	}
	if it := room["items"].([]any)[0].(map[string]any); it["start"] != "10:00" {
		t.Errorf("room item = %v", it)
	}
}

func TestDayClipsAcrossMidnight(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"staff":[{"id":1,"name":"P","hours":null,"items":[
  {"kind":"block","id":1,"starts_at":"2027-01-14T22:00:00Z","ends_at":"2027-01-15T01:00:00Z"},
  {"kind":"block","id":2,"starts_at":"2027-01-15T22:00:00Z","ends_at":"2027-01-16T02:00:00Z"}]}],"resources":[]}`, nil
	}
	_, body := adminGet(t, "/admin/day", asOwner, map[string][]string{"date": {"2027-01-15"}})
	items := body["staff"].([]any)[0].(map[string]any)["items"].([]any)
	a, b := items[0].(map[string]any), items[1].(map[string]any)
	if a["start"] != "00:00" || a["end"] != "01:00" || b["start"] != "22:00" || b["end"] != "24:00" {
		t.Errorf("items = %v", items)
	}
	_ = h
}

func TestDayDSTWeekday(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(call) (string, error) { return `{"staff":[],"resources":[]}`, nil }
	adminGet(t, "/admin/day", asOwner, map[string][]string{"date": {"2027-03-28"}})
	c := h.dbCalls()[0]
	if c.args[0] != "2027-03-27T23:00:00Z" || c.args[1] != "2027-03-28T22:00:00Z" || c.args[2] != 7 {
		t.Errorf("args = %#v", c.args)
	}
	if !strings.Contains(c.sql, "h.weekday = $3") {
		t.Error("hours are not filtered by weekday")
	}
}

func TestDayPassesInactiveFlag(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"staff":[{"id":1,"name":"Mia","inactive":true,"items":[]},{"id":2,"name":"Priya","items":[]}],"resources":[]}`, nil
	}
	_, body := adminGet(t, "/admin/day", asOwner, map[string][]string{"date": {"2027-01-15"}})
	s := body["staff"].([]any)
	if s[0].(map[string]any)["inactive"] != true || s[1].(map[string]any)["inactive"] != nil {
		t.Errorf("staff = %v", s)
	}
}

func TestDayItemsShowVisitWindowPostcodeTravel(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(call) (string, error) {
		return `{"staff":[{"id":1,"name":"Priya","items":[
  {"kind":"booking","id":7,"starts_at":"2027-01-15T07:00:00Z","ends_at":"2027-01-15T08:00:00Z","label":"Ana","detail":"Survey","status":"confirmed",
   "postcode":"KF1 4RD","window_starts_at":"2027-01-15T07:00:00Z","window_ends_at":"2027-01-15T11:00:00Z","travel_minutes":30},
  {"kind":"booking","id":8,"starts_at":"2027-01-15T12:00:00Z","ends_at":"2027-01-15T13:00:00Z","label":"Bo","detail":"Cut","status":"confirmed",
   "postcode":"","window_starts_at":"","window_ends_at":"","travel_minutes":0}]}],"resources":[]}`, nil
	}
	code, body := adminGet(t, "/admin/day", asOwner, map[string][]string{"date": {"2027-01-15"}})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	items := body["staff"].([]any)[0].(map[string]any)["items"].([]any)
	v, b := items[0].(map[string]any), items[1].(map[string]any)
	if v["window"] != "8-12" || v["postcode"] != "KF1 4RD" || v["travel_minutes"] != 30.0 {
		t.Errorf("visit item = %v", v)
	}
	for _, k := range []string{"window", "postcode", "travel_minutes", "address", "access_notes"} {
		if _, has := b[k]; has {
			t.Errorf("at-business item has %q: %v", k, b)
		}
	}
	if _, has := v["address"]; has {
		t.Error("the day list must not carry the address")
	}
	if got := shortWindow("2027-01-15T07:30:00Z", "2027-01-15T11:00:00Z", time.UTC); got != "7:30-11" {
		t.Errorf("shortWindow = %q", got)
	}
	if shortWindow("", "", time.UTC) != "" {
		t.Error("an empty window must stay empty")
	}
}
