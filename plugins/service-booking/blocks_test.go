package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const blockBody = `{"op":"save","row":{"owner_kind":"staff","owner_id":1,"date":"2027-01-15","start":"14:00","end":"15:00","note":"Lunch"}}`

const blockOK = `{"target_ok":true,"id":4,"hits":[]}`

func TestBlockSaveValidation(t *testing.T) {
	h := newFakeHost(t)
	with := func(from, to string) string { return strings.Replace(blockBody, from, to, 1) }
	cases := []struct{ name, body, msg string }{
		{"delete", `{"op":"delete","row":{}}`, "use POST /admin/blocks/{id}/delete"},
		{"bad op", `{"op":"x","row":{}}`, "op is save or delete"},
		{"kind", with(`"staff"`, `"room"`), "a block is for a person or a room"},
		{"owner", with(`"owner_id":1`, `"owner_id":0`), "pick a person or a room"},
		{"date", with(`2027-01-15`, `tomorrow`), "the date is YYYY-MM-DD"},
		{"step", with(`14:00`, `14:02`), "times are HH:MM in steps of 5 minutes"},
		{"start 24", with(`"start":"14:00"`, `"start":"24:00"`), "times are HH:MM in steps of 5 minutes"},
		{"order", with(`"end":"15:00"`, `"end":"14:00"`), "the block ends after it starts"},
		{"note", with(`Lunch`, strings.Repeat("a", 201)), "the note is up to 200 characters"},
		{"control", with(`Lunch`, `a\u0007b`), "the note is up to 200 characters"},
		{"unknown key", with(`"note"`, `"x":1,"note"`), "bad request"},
	}
	for _, c := range cases {
		code, body := adminPost(t, "/admin/blocks", nil, asOwner, c.body)
		if code != http.StatusBadRequest || body["error"] != c.msg {
			t.Errorf("%s: %d %v, want 400 %q", c.name, code, body["error"], c.msg)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a bad request reached the database")
	}
}

func TestBlockSaveOutcomes(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	if code, _ := adminPost(t, "/admin/blocks", nil, nil, blockBody); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	h.answer = func(call) (string, error) { return blockOK, nil }
	code, body := adminPost(t, "/admin/blocks", nil, asEditor, blockBody)
	if code != http.StatusOK || body["id"] != 4.0 {
		t.Fatalf("%d %v", code, body)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if !strings.Contains(c.sql, freeCellCond) {
		t.Error("the free-cell rule is missing")
	}
	if c.args[0] != "staff" || c.args[1] != int64(1) || c.args[2] != "2027-01-15T13:00:00Z" || c.args[3] != "2027-01-15T14:00:00Z" ||
		c.args[4] != "Lunch" || c.args[5] != "u-editor" {
		t.Errorf("args = %#v", c.args)
	}
	h.answer = func(call) (string, error) { return `{"target_ok":false,"id":null,"hits":[]}`, nil }
	if code, _ := adminPost(t, "/admin/blocks", nil, asOwner, blockBody); code != http.StatusNotFound {
		t.Errorf("unknown owner = %d", code)
	}
	h.answer = func(call) (string, error) {
		return `{"target_ok":true,"id":null,"hits":[{"kind":"booking","first":"2027-01-15T13:00:00Z","end":"2027-01-15T14:00:00Z"}]}`, nil
	}
	code, body = adminPost(t, "/admin/blocks", nil, asOwner, blockBody)
	if code != http.StatusConflict || body["error"] != "in the way: booking 14:00-15:00" {
		t.Errorf("%d %v", code, body)
	}
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: violates check constraint "sbk_blocks_all_cells"`}
	}
	if code, _ := adminPost(t, "/admin/blocks", nil, asOwner, blockBody); code != http.StatusConflict {
		t.Errorf("lost race = %d", code)
	}
	h.answer = func(call) (string, error) { return "", errors.New("private detail") }
	code, body = adminPost(t, "/admin/blocks", nil, asOwner, blockBody)
	if code != http.StatusServiceUnavailable || strings.Contains(body["error"].(string), "private") {
		t.Errorf("%d %v", code, body)
	}
}

func TestBlockEndOfDay(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return blockOK, nil }
	body := strings.Replace(blockBody, `"end":"15:00"`, `"end":"24:00"`, 1)
	if code, _ := adminPost(t, "/admin/blocks", nil, asOwner, body); code != http.StatusOK {
		t.Fatal(code)
	}
	if got := h.dbCalls()[0].args[3]; got != "2027-01-16T00:00:00Z" {
		t.Errorf("end = %v", got)
	}
}

func TestBlockDelete(t *testing.T) {
	h := newFakeHost(t)
	del := func(u *sdk.HTTPUser, id string) int {
		code, _ := adminPost(t, "/admin/blocks/{id}/delete", map[string]string{"id": id}, u, "")
		return code
	}
	if del(nil, "4") != http.StatusForbidden {
		t.Error("no user")
	}
	if del(asEditor, "x") != http.StatusNotFound {
		t.Error("bad id")
	}
	if del(asEditor, "4") != http.StatusOK {
		t.Error("delete")
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if !strings.Contains(c.sql, "DELETE FROM sbk_cells WHERE block_id") || !strings.Contains(c.sql, "DELETE FROM sbk_blocks") {
		t.Errorf("sql = %s", c.sql)
	}
	h.answer = func(call) (string, error) { return "", errors.New("x") }
	if del(asOwner, "4") != http.StatusServiceUnavailable {
		t.Error("host error")
	}
}
