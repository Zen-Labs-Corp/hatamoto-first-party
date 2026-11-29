package main

import (
	"net/http"
	"strings"
	"testing"
)

func blockHost(t *testing.T, cell string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return cell, nil }
	return h
}

func postBlock(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/blocks", nil, asEditor, body)
}

func TestBlockRefusedOverBookings(t *testing.T) {
	blockHost(t, `{"id":null,"target_ok":true,"hits":[{"label":"201","guest":"Ito","first":"2027-03-18","last":"2027-03-19"},
{"label":"202","guest":"","first":"2027-03-20","last":"2027-03-20"}]}`)
	status, body := postBlock(t, `{"scope":"hotel","first_night":"2027-03-18","last_night":"2027-03-20","note":"Repairs"}`)
	msg, _ := body["error"].(string)
	if status != http.StatusConflict || !strings.Contains(msg, "Ito, 201: 18-19 Mar") || !strings.Contains(msg, "held, 202: 20 Mar") {
		t.Errorf("%d %v", status, body)
	}
}

func TestBlockInsertsClosedDates(t *testing.T) {
	h := blockHost(t, `{"id":5,"target_ok":true,"hits":[]}`)
	for _, c := range []struct {
		name, body string
		args       []any
	}{
		{"hotel", `{"scope":"hotel","first_night":"2027-03-18","last_night":"2027-03-20","note":" Repairs "}`,
			[]any{"hotel", nil, nil, "2027-03-18", "2027-03-20", "Repairs"}},
		{"room type", `{"scope":"room_type","room_type_id":"r1","first_night":"2027-03-18","last_night":"2027-03-18"}`,
			[]any{"room_type", nil, "r1", "2027-03-18", "2027-03-18", ""}},
		{"unit", `{"scope":"unit","unit_id":3,"first_night":"2027-03-18","last_night":"2027-03-19"}`,
			[]any{"unit", int64(3), nil, "2027-03-18", "2027-03-19", ""}},
	} {
		h.calls = nil
		status, body := postBlock(t, c.body)
		if status != http.StatusOK || body["id"] != 5.0 {
			t.Fatalf("%s: %d %v", c.name, status, body)
		}
		got := h.calls[0].args
		for i, w := range c.args {
			if got[i] != w {
				t.Errorf("%s: arg %d = %#v, want %#v", c.name, i+1, got[i], w)
			}
		}
	}
	sql := h.calls[0].sql
	for _, want := range []string{"INSERT INTO stay_closed_dates (unit_id, room_type_id, first_night, last_night, note)",
		"n.ical_event_id IS NULL AND (n.booking_id IS NOT NULL OR n.expires_at > now())"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	if strings.Contains(sql, "reason") {
		t.Error("the column is note")
	}
	assertGuardWords(t, sql)
}

func TestBlockValidation(t *testing.T) {
	h := blockHost(t, `{"id":5,"target_ok":true,"hits":[]}`)
	for name, body := range map[string]string{
		"scope":       `{"scope":"floor","first_night":"2027-03-18","last_night":"2027-03-18"}`,
		"no scope":    `{"first_night":"2027-03-18","last_night":"2027-03-18"}`,
		"unit id":     `{"scope":"unit","first_night":"2027-03-18","last_night":"2027-03-18"}`,
		"room type":   `{"scope":"room_type","room_type_id":"a/b","first_night":"2027-03-18","last_night":"2027-03-18"}`,
		"hotel + id":  `{"scope":"hotel","unit_id":3,"first_night":"2027-03-18","last_night":"2027-03-18"}`,
		"date":        `{"scope":"hotel","first_night":"18/03/2027","last_night":"2027-03-18"}`,
		"order":       `{"scope":"hotel","first_night":"2027-03-19","last_night":"2027-03-18"}`,
		"too long":    `{"scope":"hotel","first_night":"2027-03-18","last_night":"2030-03-18"}`,
		"note":        `{"scope":"hotel","first_night":"2027-03-18","last_night":"2027-03-18","note":"` + strings.Repeat("a", 201) + `"}`,
		"unknown key": `{"scope":"hotel","first_night":"2027-03-18","last_night":"2027-03-18","reason":"x"}`,
	} {
		if status, _ := postBlock(t, body); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if len(h.calls) != 0 {
		t.Error("an invalid block reached the database")
	}
	if status, _ := adminPost(t, "/admin/blocks", nil, nil, `{}`); status != http.StatusForbidden {
		t.Errorf("no user: %d", status)
	}
	h.answer = func(call) (string, error) { return `{"id":null,"target_ok":false,"hits":[]}`, nil }
	if status, _ := postBlock(t, `{"scope":"unit","unit_id":99,"first_night":"2027-03-18","last_night":"2027-03-18"}`); status != http.StatusNotFound {
		t.Errorf("unknown unit: %d, want 404", status)
	}
}

func TestBlockDelete(t *testing.T) {
	h := newFakeHost(t)
	status, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": "5"}, asEditor, "")
	if c := h.calls[0]; status != http.StatusOK || c.sql != `DELETE FROM stay_closed_dates WHERE id = $1` || c.args[0] != int64(5) {
		t.Errorf("%d %v", status, h.calls)
	}
	callHost = func(fn string, args, out any) error { return jsonInto(`{"rows_affected":0}`, out) }
	if status, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": "5"}, asEditor, ""); status != http.StatusNotFound {
		t.Errorf("no row: %d, want 404", status)
	}
	if status, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": "x"}, asEditor, ""); status != http.StatusNotFound {
		t.Errorf("bad id: %d, want 404", status)
	}
	if status, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": "5"}, nil, ""); status != http.StatusForbidden {
		t.Errorf("no user: %d", status)
	}
}
