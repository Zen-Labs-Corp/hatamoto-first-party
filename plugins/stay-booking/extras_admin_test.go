package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func postExtras(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/extras", nil, asOwner, body)
}

func extraBody(mod ...string) string {
	s := `{"op":"save","row":{"code":"breakfast","name":"Breakfast","unit":"guest_night","price_cents":1200,"cap_per_night":null,"active":true,"sort":1}}`
	for i := 0; i+1 < len(mod); i += 2 {
		s = strings.Replace(s, mod[i], mod[i+1], 1)
	}
	return s
}

func TestExtrasSave(t *testing.T) {
	h, _ := ratesHost(t)
	status, body := postExtras(t, extraBody())
	if c := h.calls[0]; status != http.StatusOK || body["id"] != 5.0 || !strings.Contains(c.sql, "INSERT INTO stay_extras (code, name, unit, price_cents, cap_per_night, active, sort)") ||
		fmt.Sprint(c.args) != fmt.Sprint([]any{"breakfast", "Breakfast", "guest_night", int64(1200), nil, true, 1}) {
		t.Errorf("insert: %d %v %v", status, body, h.calls)
	}
	h.calls = nil
	status, _ = postExtras(t, `{"op":"save","row":{"id":4,"code":"crib","name":"Crib","unit":"night","price_cents":0,"cap_per_night":2,"active":false,"sort":-3}}`)
	if c := h.calls[0]; status != http.StatusOK || !strings.Contains(c.sql, "UPDATE stay_extras SET code = $2") ||
		fmt.Sprint(c.args) != fmt.Sprint([]any{int64(4), "crib", "Crib", "night", int64(0), 2, false, -3}) {
		t.Errorf("update: %d %v", status, h.calls)
	}
	for _, unit := range []string{"stay", "night", "guest", "guest_night"} {
		if status, _ := postExtras(t, extraBody(`"guest_night"`, `"`+unit+`"`)); status != http.StatusOK {
			t.Errorf("unit %s: %d", unit, status)
		}
	}
	for _, cap := range []string{`0`, `10000`} {
		if status, _ := postExtras(t, extraBody(`"cap_per_night":null`, `"cap_per_night":`+cap)); status != http.StatusOK {
			t.Errorf("cap %s: %d", cap, status)
		}
	}
}

func TestExtrasValidation(t *testing.T) {
	h, _ := ratesHost(t)
	for name, body := range map[string]string{
		"per_stay kind":  extraBody(`"guest_night"`, `"per_stay"`),
		"unit empty":     extraBody(`"guest_night"`, `""`),
		"kind key":       extraBody(`"unit":"guest_night"`, `"kind":"per_stay"`),
		"cap -1":         extraBody(`"cap_per_night":null`, `"cap_per_night":-1`),
		"cap 10001":      extraBody(`"cap_per_night":null`, `"cap_per_night":10001`),
		"cap text":       extraBody(`"cap_per_night":null`, `"cap_per_night":"2"`),
		"price":          extraBody(`1200`, `100000000`),
		"negative price": extraBody(`1200`, `-1`),
		"code":           extraBody(`"breakfast"`, `"Break fast"`),
		"code long":      extraBody(`"breakfast"`, `"`+strings.Repeat("a", 41)+`"`),
		"name":           extraBody(`"Breakfast"`, `""`),
		"name long":      extraBody(`"Breakfast"`, `"`+strings.Repeat("a", 81)+`"`),
		"sort":           extraBody(`"sort":1`, `"sort":10001`),
		"op":             `{"op":"upsert","row":{}}`,
		"no row":         `{"op":"save"}`,
		"delete no id":   `{"op":"delete","row":{}}`,
	} {
		if status, _ := postExtras(t, body); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused request reached the database: %.80q", h.calls[0].sql)
	}
}

func TestExtrasRefusals(t *testing.T) {
	h := newFakeHost(t)
	var answer string
	var err error
	h.answer = func(call) (string, error) { return answer, err }
	err = &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: duplicate key value violates unique constraint "stay_extras_code_key"`}
	if status, _ := postExtras(t, extraBody()); status != http.StatusConflict {
		t.Errorf("duplicate code: %d, want 409", status)
	}
	err = nil
	for _, c := range []struct {
		cell string
		want int
	}{{`{"deleted":false,"exists":true}`, 409}, {`{"deleted":false,"exists":false}`, 404}, {`{"deleted":true,"exists":true}`, 200}} {
		answer = c.cell
		if status, _ := postExtras(t, `{"op":"delete","row":{"id":3}}`); status != c.want {
			t.Errorf("delete answered %s: %d, want %d", c.cell, status, c.want)
		}
	}
	if !strings.Contains(extraDeleteSQL, "stay_booking_extras") {
		t.Error("an extra that a booking carries must be kept")
	}
	answer = `[{"id":1,"code":"breakfast","name":"Breakfast","unit":"guest_night","price_cents":1200,"cap_per_night":null,"active":true,"sort":1}]`
	status, body := adminGet(t, "/admin/extras", asOwner, nil)
	if extras, _ := body["extras"].([]any); status != 200 || len(extras) != 1 || extras[0].(map[string]any)["unit"] != "guest_night" {
		t.Errorf("list: %d %v", status, body)
	}
	assertGuardWords(t, listExtrasAdminSQL)
}

func TestExtrasAdminPG(t *testing.T) {
	e := openPG(t)
	pgFixture(t, e, 1)
	if status, body := postExtras(t, extraBody()); status != 200 {
		t.Fatalf("save: %d %v", status, body)
	}
	if status, _ := postExtras(t, extraBody()); status != http.StatusConflict {
		t.Errorf("duplicate code: %d, want 409", status)
	}
	id := count(t, e, `SELECT id FROM stay_extras WHERE code = 'breakfast'`)
	if status, _ := postExtras(t, fmt.Sprintf(`{"op":"save","row":{"id":%d,"code":"breakfast","name":"Breakfast buffet","unit":"guest","price_cents":1500,"cap_per_night":4,"active":true,"sort":2}}`, id)); status != 200 {
		t.Errorf("update: %d", status)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_extras WHERE id = $1 AND unit = 'guest' AND cap_per_night = 4 AND price_cents = 1500`, id); n != 1 {
		t.Error("extra not updated")
	}
	status, body := adminGet(t, "/admin/extras", asOwner, nil)
	if extras, _ := body["extras"].([]any); status != 200 || len(extras) != 1 || extras[0].(map[string]any)["name"] != "Breakfast buffet" {
		t.Errorf("list: %d %v", status, body)
	}
	// What a guest is offered follows the editor, with the cap.
	if got, err := listExtras(stayQuery{CheckIn: "2027-03-14", CheckOut: "2027-03-16", Adults: 2}); err != nil || len(got) != 1 || got[0].Left != 4 || got[0].Unit != "guest" {
		t.Errorf("guest-facing list = %+v %v", got, err)
	}
	// Used by a booking: kept (409); unused: deleted.
	bid := seedBookingNights(t, e, "EXTRA001", "confirmed", "101", "Ito", "2027-03-14", "2027-03-16")
	seed(t, e, `INSERT INTO stay_booking_extras (booking_id, extra_id, qty, unit_cents, total_cents) VALUES ($1, $2, 1, 1500, 3000)`, bid, id)
	del := fmt.Sprintf(`{"op":"delete","row":{"id":%d}}`, id)
	if status, _ := postExtras(t, del); status != http.StatusConflict {
		t.Errorf("extra in use: %d, want 409", status)
	}
	seed(t, e, `DELETE FROM stay_booking_extras`)
	if status, _ := postExtras(t, del); status != 200 {
		t.Errorf("unused extra: %d, want 200", status)
	}
	if status, _ := postExtras(t, del); status != http.StatusNotFound {
		t.Errorf("deleted twice: %d, want 404", status)
	}
}
