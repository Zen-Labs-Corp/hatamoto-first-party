package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const validService = `{"name":"Dinner","weekdays":[4,2,3,3],"first_seating":"18:00","last_seating":"21:30",
"turn_1_2":90,"turn_3_4":105,"turn_5_6":120,"turn_7_plus":150,"pacing_covers":20,"mode":"tables","covers_cap":null,"walkin_pct":10}`

func postKind(t *testing.T, kind, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/setup/{kind}", map[string]string{"kind": kind}, asOwner, body)
}

func TestServiceInsert(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":4}`, nil }
	code, body := postKind(t, "services", validService)
	if code != 200 || body["id"] != 4.0 {
		t.Fatalf("insert = %d %v", code, body)
	}
	c := h.calls[0]
	if !strings.HasPrefix(c.sql, "WITH r AS (INSERT INTO tb_services") {
		t.Errorf("sql = %.60q", c.sql)
	}
	want := []any{"Dinner", "[2,3,4]", "18:00", "21:30", 90, 105, 120, 150, 20, "tables", (*int)(nil), ptr(10), ""}
	if !reflect.DeepEqual(c.args, want) {
		t.Errorf("args = %#v, want %#v", c.args, want)
	}
	assertGuardWords(t, c.sql)
}

func ptr(n int) *int { return &n }

// A blank walk-in share means "use the walkin_default_pct setting": it is
// stored as NULL, whether the key is null or absent, and 0 stays a real 0.
func TestServiceWalkinDefault(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want *int
	}{
		"null":   {strings.Replace(validService, `"walkin_pct":10`, `"walkin_pct":null`, 1), nil},
		"absent": {strings.Replace(validService, `,"walkin_pct":10`, ``, 1), nil},
		"zero":   {strings.Replace(validService, `"walkin_pct":10`, `"walkin_pct":0`, 1), ptr(0)},
	} {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return `{"id":4}`, nil }
		if code, body := postKind(t, "services", tc.body); code != 200 {
			t.Fatalf("%s: %d %v", name, code, body)
		}
		got := h.calls[0].args[11]
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: arg = %#v, want %#v", name, got, tc.want)
		}
	}
}

func TestServiceUpdateCovers(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":9}`, nil }
	body := strings.Replace(strings.Replace(validService, `"mode":"tables","covers_cap":null`, `"mode":"covers","covers_cap":40`, 1), `{"name"`, `{"id":9,"name"`, 1)
	if code, _ := postKind(t, "services", body); code != 200 {
		t.Fatalf("update = %d", code)
	}
	c := h.calls[0]
	if !strings.HasPrefix(c.sql, "WITH r AS (UPDATE tb_services") || !strings.Contains(c.sql, "WHERE id = $1") || !strings.Contains(c.sql, "updated_at = now()") {
		t.Errorf("sql = %.80q", c.sql)
	}
	if c.args[0] != int64(9) || len(c.args) != 14 || c.args[11] == nil {
		t.Errorf("args = %#v", c.args)
	}
	assertGuardWords(t, c.sql)
}

func TestServiceInvalid(t *testing.T) {
	h := newFakeHost(t)
	mod := func(from, to string) string { return strings.Replace(validService, from, to, 1) }
	for name, tc := range map[string]struct{ body, msg string }{
		"empty name":      {mod(`"Dinner"`, `""`), "the name is 1 to 60 characters"},
		"long name":       {mod(`"Dinner"`, `"`+strings.Repeat("x", 61)+`"`), "the name is 1 to 60 characters"},
		"no weekday":      {mod(`[4,2,3,3]`, `[]`), "pick at least one weekday"},
		"weekday 8":       {mod(`[4,2,3,3]`, `[8]`), "pick at least one weekday"},
		"weekday 0":       {mod(`[4,2,3,3]`, `[0,1]`), "pick at least one weekday"},
		"bad time":        {mod(`"18:00"`, `"6pm"`), "times are HH:MM"},
		"time 24:00":      {mod(`"21:30"`, `"24:00"`), "times are HH:MM"},
		"last before":     {mod(`"21:30"`, `"17:00"`), "the last seating is before the first"},
		"turn too short":  {mod(`"turn_1_2":90`, `"turn_1_2":14`), "turn times are 15 to 480 minutes"},
		"turn too long":   {mod(`"turn_7_plus":150`, `"turn_7_plus":481`), "turn times are 15 to 480 minutes"},
		"pacing":          {mod(`"pacing_covers":20`, `"pacing_covers":501`), "pacing is 0 to 500 covers per 15 minutes"},
		"mode":            {mod(`"tables"`, `"seats"`), "mode is tables or covers"},
		"covers no cap":   {mod(`"mode":"tables"`, `"mode":"covers"`), "covers mode needs a cap of 1 to 500 covers per 15 minutes"},
		"covers cap zero": {mod(`"mode":"tables","covers_cap":null`, `"mode":"covers","covers_cap":0`), "covers mode needs a cap of 1 to 500 covers per 15 minutes"},
		"tables with cap": {mod(`"covers_cap":null`, `"covers_cap":5`), "tables mode has no covers cap"},
		"walk-in":         {mod(`"walkin_pct":10`, `"walkin_pct":101`), "walk-in share is 0 to 100 percent"},
		"negative id":     {mod(`{"name"`, `{"id":-1,"name"`), "bad request"},
		"unknown key":     {mod(`{"name"`, `{"extra":1,"name"`), "bad request"},
		"control char":    {mod(`"Dinner"`, `"Din\nner"`), "the name is 1 to 60 characters"},
	} {
		code, body := postKind(t, "services", tc.body)
		if code != http.StatusBadRequest || body["error"] != tc.msg {
			t.Errorf("%s: %d %v, want 400 %q", name, code, body, tc.msg)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls for invalid bodies: %d", len(h.calls))
	}
}

func TestServiceDuplicateName(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", dbErr(`duplicate key value violates unique constraint "tb_services_name_key"`)
	}
	code, body := postKind(t, "services", validService)
	if code != http.StatusConflict || body["error"] != "that service name is already used" {
		t.Errorf("duplicate = %d %v", code, body)
	}
}

func TestServiceList(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[{"id":1,"name":"Lunch","weekdays":[1,2]}]`, nil }
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/setup/{kind}", PathValues: map[string]string{"kind": "services"}, User: asEditor})
	if res.Status != 200 || !strings.Contains(res.Body, `"Lunch"`) {
		t.Errorf("list = %d %q", res.Status, res.Body)
	}
	assertGuardWords(t, h.calls[0].sql)
}

func TestSaveServiceConfirmText(t *testing.T) {
	long := strings.Repeat("a", 301)
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":4}`, nil }
	body := strings.Replace(validService, `"walkin_pct":10`, `"walkin_pct":10,"confirm_text":"`+long+`"`, 1)
	if code, _ := postKind(t, "services", body); code != 400 {
		t.Errorf("301 characters = %d, want 400", code)
	}
	body = strings.Replace(validService, `"walkin_pct":10`, `"walkin_pct":10,"confirm_text":"  I accept the tasting terms  "`, 1)
	if code, _ := postKind(t, "services", body); code != 200 {
		t.Fatalf("valid text = %d", code)
	}
	args := h.calls[len(h.calls)-1].args
	if got := args[len(args)-1]; got != "I accept the tasting terms" {
		t.Errorf("stored value = %#v", got)
	}
	body = strings.Replace(validService, `"walkin_pct":10`, `"walkin_pct":10,"confirm_text":"bad\u0007text"`, 1)
	if code, _ := postKind(t, "services", body); code != 400 {
		t.Errorf("control character = %d, want 400", code)
	}
}
