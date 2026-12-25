package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var lostRace = &sdk.HostError{Code: sdk.ErrInvalidArgument,
	Message: `database: new row for relation "stay_holds" violates check constraint "stay_holds_all_nights"`}

const heldCell = `{"held":true,"hold_id":7,"code":"ABCDEFGHJK","unit_id":11,"expires_at":"2027-05-10T10:30:00Z"}`

// availCell is an availability answer: one room type with the given free
// units, one plan, base price 10000 for 2 adults.
func availCell(units string) string {
	return `{"room_types":[{"id":"r1","name":"Double","max_adults":2,"max_children":1,"closed":false,"free_units":` + units + `}],
"plans":[{"id":1,"code":"flex","name":"Flex","payment_mode":"full"}],
"prices":[{"rate_plan_id":1,"room_type_id":"r1","adults":2,"cents":10000}]}`
}

func holdReq() holdRequest {
	return holdRequest{RoomTypeID: "r1", RatePlanID: 1, CheckIn: "2027-05-10", CheckOut: "2027-05-13", Adults: 2}
}

// holdHost answers the availability read with units and each hold write with
// the next of writes (a cell, or an error).
func holdHost(t *testing.T, units string, writes ...any) (*fakeHost, *int) {
	h := newFakeHost(t)
	w := 0
	h.answer = func(c call) (string, error) {
		if !strings.HasPrefix(c.sql, "WITH w AS (SELECT $1::text AS rt") {
			return availCell(units), nil
		}
		var a any = lostRace
		if w < len(writes) {
			a = writes[w]
		} else if len(writes) > 0 {
			a = writes[len(writes)-1]
		}
		w++
		if err, ok := a.(error); ok {
			return "", err
		}
		return a.(string), nil
	}
	return h, &w
}

func countWrites(h *fakeHost) (reads, writes int) {
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO stay_nights") {
			writes++
		} else {
			reads++
		}
	}
	return
}

func TestHoldUnitIsOneStatement(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return heldCell, nil }
	r := holdReq()
	r.ChildAges = []int{3}
	res, err := holdUnit(r, 30, "ABCDEFGHJK", quote{Currency: "EUR", TotalCents: 30000})
	if err != nil || res.Status != "held" || res.HoldID != 7 || res.UnitID != 11 || res.Code != "ABCDEFGHJK" {
		t.Fatalf("%+v %v", res, err)
	}
	calls := h.dbCalls()
	if len(calls) != 1 || calls[0].fn != sdk.FnDBQuery {
		t.Fatalf("%d calls, want exactly one db.query: %+v", len(calls), calls)
	}
	sql := calls[0].sql
	if !strings.HasPrefix(sql, "WITH") {
		t.Errorf("SQL starts with %.20q", sql)
	}
	for _, want := range []string{"generate_series", "INSERT INTO stay_nights", "ON CONFLICT (unit_id, night)", "stay_holds",
		"INSERT INTO stay_holds", "make_interval(mins => $4::int)", "expires_at <= now()", "stay_closed_dates", "(SELECT count(*) FROM n)"} {
		if !strings.Contains(sql, want) {
			t.Errorf("the hold statement lacks %q", want)
		}
	}
	if strings.Contains(sql, ";") || strings.Contains(sql, "DO NOTHING") {
		t.Error("one statement, and never DO NOTHING (partial nights)")
	}
	for _, v := range []string{"r1", "2027-05-10", "ABCDEFGHJK", "EUR"} {
		if strings.Contains(sql, v) {
			t.Errorf("input value %q is in the SQL", v)
		}
	}
	if got := jsonText(calls[0].args); got != `["r1","2027-05-10","2027-05-13",30,"ABCDEFGHJK",1,2,"[3]","{\"nights\":null,\"room_cents\":0,\"fees\":null,\"tax_cents\":0,\"city_tax_cents\":0,\"city_tax_at_hotel\":false,\"total_cents\":30000,\"due_at_hotel_cents\":0,\"currency\":\"EUR\"}",false]` {
		t.Errorf("args %s", got)
	}
	assertGuardWords(t, sql)
}

func TestHoldUnitNoFreeUnit(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"held":false,"hold_id":null,"code":null,"unit_id":null,"expires_at":null}`, nil
	}
	res, err := holdUnit(holdReq(), 30, "ABCDEFGHJK", quote{})
	if err != nil || res.Status != "unavailable" || res.Reason != "sold_out" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestHoldUnitRuleRefusal(t *testing.T) {
	for _, rule := range []string{"arrival_day", "departure_day", "gap"} {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) {
			return `{"held":false,"picked":false,"rule":"` + rule + `"}`, nil
		}
		res, err := holdUnit(holdReq(), 30, "ABCDEFGHJK", quote{})
		if err != nil || res.Status != "unavailable" || res.Reason != rule {
			t.Errorf("%s: %+v %v", rule, res, err)
		}
	}
}

func TestHoldUnitOverrideIsAnArgument(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return heldCell, nil }
	r := holdReq()
	r.Override = true
	if _, err := holdUnit(r, 30, "ABCDEFGHJK", quote{}); err != nil {
		t.Fatal(err)
	}
	if got := h.dbCalls()[0].args[9]; got != true {
		t.Errorf("override arg = %v", got)
	}
}

func TestHoldPickedNotHeldIsRetried(t *testing.T) {
	h, _ := holdHost(t, "[11,12]", `{"held":false,"picked":true}`, heldCell)
	res, err := hold(holdReq())
	if err != nil || res.Status != "held" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, w := countWrites(h); w != 2 {
		t.Errorf("%d writes, want 2", w)
	}
}

func TestHoldRetriesLostRace(t *testing.T) {
	h, _ := holdHost(t, "[11,12]", lostRace, heldCell)
	res, err := hold(holdReq())
	if err != nil || res.Status != "held" || res.UnitID != 11 {
		t.Fatalf("%+v %v", res, err)
	}
	if r, w := countWrites(h); r != 1 || w != 2 {
		t.Errorf("%d reads, %d writes, want 1 and 2", r, w)
	}
	var codes []any
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO stay_nights") {
			codes = append(codes, c.args[4])
		}
	}
	if codes[0] == codes[1] {
		t.Errorf("a retry must use a new code: %v", codes)
	}
}

func TestHoldStopsOnHostError(t *testing.T) {
	h, _ := holdHost(t, "[11,12]", &sdk.HostError{Code: sdk.ErrTimeout, Message: "timeout"})
	if _, err := hold(holdReq()); err == nil {
		t.Fatal("a host error must be returned")
	}
	if _, w := countWrites(h); w != 1 {
		t.Errorf("%d writes, want 1 (no retry)", w)
	}
}

func TestHoldBoundedAttempts(t *testing.T) {
	h, _ := holdHost(t, "[11,12]", lostRace)
	res, err := hold(holdReq())
	if err != nil || res.Status != "unavailable" || res.Reason != "sold_out" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, w := countWrites(h); w != 3 {
		t.Errorf("%d writes, want 3 (2 free units + 1)", w)
	}
}

func TestHoldNoFreeUnitAnswer(t *testing.T) {
	h, _ := holdHost(t, "[11]", `{"held":false}`)
	res, err := hold(holdReq())
	if err != nil || res.Status != "unavailable" || res.Reason != "sold_out" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, w := countWrites(h); w != 1 {
		t.Errorf("%d writes, want 1", w)
	}
}

func TestHoldUnavailableNoWrite(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"room_types":[{"id":"r1","max_adults":2,"max_children":1,"free_units":[11]}],
"plans":[{"id":1,"code":"flex","payment_mode":"full"}],
"prices":[{"rate_plan_id":1,"room_type_id":"r1","adults":2,"cents":10000}],
"restrictions":[{"first_night":"2027-05-10","last_night":"2027-05-10","min_stay":5}]}`, nil
	}
	res, err := hold(holdReq())
	if err != nil || res.Status != "unavailable" || res.Reason != "min_stay" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, w := countWrites(h); w != 0 {
		t.Errorf("%d writes, want 0", w)
	}
}

func TestHoldInvalidNoDBCall(t *testing.T) {
	h := newFakeHost(t)
	r := holdReq()
	r.CheckOut = r.CheckIn
	res, err := hold(r)
	if err != nil || res.Status != "invalid" || len(h.dbCalls()) != 0 {
		t.Fatalf("%+v %v %d calls", res, err, len(h.dbCalls()))
	}
}

func TestHoldMinutesIsAnArgument(t *testing.T) {
	h, _ := holdHost(t, "[11]", heldCell)
	h.settings = `{"hold_minutes":45}`
	if _, err := hold(holdReq()); err != nil {
		t.Fatal(err)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO stay_nights") && c.args[3] != int64(45) {
			t.Errorf("hold minutes arg = %v", c.args[3])
		}
	}
}

func TestHoldCodeAlphabet(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c, err := newHoldCode()
		if err != nil || len(c) != 10 {
			t.Fatalf("%q %v", c, err)
		}
		for _, r := range c {
			if !strings.ContainsRune(codeAlphabet, r) {
				t.Fatalf("%q has %q outside the alphabet", c, r)
			}
		}
		seen[c] = true
	}
	if len(seen) < 199 {
		t.Errorf("only %d distinct codes in 200", len(seen))
	}
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
