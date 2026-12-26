package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// holdDoc is an availability answer: one dinner service, two tables of two
// to four seats in one area.
const holdDoc = `{"services":[{"id":1,"name":"Dinner","first":"19:00","last":"21:00","turn":[90,90,120,150],"pace":0,"mode":"tables","covers_cap":null,"walkin":0,"confirm_text":""}],
"areas":[{"id":7,"name":"Inside","code":"inside"}],
"tables":[{"id":11,"label":"T1","area_id":7,"min_seats":2,"max_seats":4},{"id":12,"label":"T2","area_id":7,"min_seats":2,"max_seats":4}],
"combos":[],"claims":[],"counts":[],"self":null}`

// holdHost answers the calls hold makes; holdAnswer(n) is the answer of the
// n-th holdSQL call (1-based).
func holdHost(t *testing.T, holdAnswer func(n int) (string, error)) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	holds := 0
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH d AS (DELETE FROM tb_holds"):
			return `{"released":0}`, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb((SELECT count(*) FROM tb_holds"):
			return `false`, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(count(*)) FROM tb_bookings WHERE email"):
			return `0`, nil
		case strings.HasPrefix(c.sql, "WITH svc AS"):
			return holdDoc, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'priority'"):
			return `[]`, nil
		case strings.HasPrefix(c.sql, "WITH p AS"):
			holds++
			return holdAnswer(holds)
		case strings.HasPrefix(c.sql, "WITH used AS (INSERT INTO tb_meta"):
			return `true`, nil
		case strings.HasPrefix(c.sql, "SELECT jsonb_build_object(\n 'codes'"):
			return `{"codes":[],"tables":true}`, nil
		case strings.HasPrefix(c.sql, "WITH i AS (INSERT INTO tb_meta"):
			return `"` + strings.Repeat("ab", 32) + `"`, nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func holdCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH p AS") {
			out = append(out, c)
		}
	}
	return out
}

var goodReq = holdRequest{Date: "2027-01-15", Time: "19:00", Party: 2, ServiceID: 1}

const heldAnswer = `{"hold_id":5,"booking_id":9,"expires_at":"2027-01-10T09:10:00Z"}`

func TestHoldArgsShape(t *testing.T) {
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	res, err := hold(goodReq)
	if err != nil || res.Status != "held" || res.BookingID != 9 || res.HoldID != 5 || !tokenRe.MatchString(res.Secret) {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	calls := holdCalls(h)
	if len(calls) != 1 {
		t.Fatalf("%d hold statements", len(calls))
	}
	a := calls[0].args
	// Smallest table first: T1 (11), 90 minutes = 6 cells from 19:00 UTC (Lisbon is UTC+0 in January).
	if a[0] != int64(1) || a[1] != "Dinner" || a[2] != int64(7) || a[3] != "Inside" ||
		a[4] != "2027-01-15T19:00:00Z" || a[5] != "2027-01-15T20:30:00Z" || a[6] != 2 || a[7] != "[11]" || a[9] != 10 {
		t.Errorf("args = %#v", a)
	}
	var cs []string
	if err := json.Unmarshal([]byte(a[8].(string)), &cs); err != nil || len(cs) != 6 || cs[0] != "2027-01-15T19:00:00Z" || cs[5] != "2027-01-15T20:15:00Z" {
		t.Errorf("cells = %v, %v", a[8], err)
	}
	if a[10] == res.Secret || a[11] == res.Secret || a[10] == a[11] || len(a[10].(string)) != 64 {
		t.Errorf("hashes %v %v for secret %q", a[10], a[11], res.Secret)
	}
	if a[12] != noLimit || a[13] != noLimit {
		t.Errorf("caps = %v %v", a[12], a[13])
	}
	assertGuardWords(t, holdSQL)
	assertGuardWords(t, releaseLapsedSQL)
	assertGuardWords(t, holdCapSQL)
	// No rule: the plan is none, with NULL references and no cancel-by.
	if a[14] != "none" || a[15].(*int64) != nil || a[16].(*int64) != nil || a[17] != "" || a[18] != int64(0) || a[19] != int64(0) || a[20] != int64(0) ||
		a[21] != "EUR" || a[22] != nil || len(a) != 23 {
		t.Errorf("plan args = %#v", a[14:])
	}
}

// withRules answers the rules read of a hold host.
func withRules(h *fakeHost, doc string) {
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'priority'") {
			return doc, nil
		}
		return inner(c)
	}
}

// TestHoldPassesPlanParams: the plan in the statement comes from the rules and
// the server's own party and start, never from the request.
func TestHoldPassesPlanParams(t *testing.T) {
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	withRules(h, `[{"id":3,"priority":1,"party_min":2,"party_max":null,"service_id":null,"weekdays":[],"first_day":null,"last_day":null,"kind":"deposit","per_guest_cents":1500,"cancel_hours":null}]`)
	if res, err := hold(goodReq); err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	a := holdCalls(h)[0].args
	// 19:00 local (UTC in January) minus the default 24 hours.
	if a[14] != "deposit" || *a[15].(*int64) != 3 || a[16].(*int64) != nil || a[18] != int64(1500) || a[19] != int64(3000) || a[20] != int64(0) ||
		a[21] != "EUR" || a[22] != "2027-01-14T19:00:00Z" {
		t.Errorf("plan args = %#v", a[14:])
	}
	rules := 0
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'priority'") {
			rules++
		}
	}
	if rules != 1 {
		t.Errorf("rules read %d times in one hold", rules)
	}
}

// TestHoldRulesErrorFailsClosed: unreadable rules never make a free booking.
func TestHoldRulesErrorFailsClosed(t *testing.T) {
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'priority'") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(c)
	}
	if _, err := hold(goodReq); err == nil || len(holdCalls(h)) != 0 {
		t.Errorf("err %v, %d hold statements", err, len(holdCalls(h)))
	}
}

const tastingRow = `{"id":4,"code":"tasting","name":"Tasting","service_id":1,"area_id":7,"weekdays":[5],"times":["19:30"],"online":true}`
const tastingEntries = `{"items":[{"slug":"t","name":"Tasting","status":"published","attributes":{"code":"tasting","price_per_person":"85.00","guests_min":2,"guests_max":4,"duration_minutes":120}}],"next_cursor":null}`

func expHold(t *testing.T) *fakeHost {
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return tastingRow, nil
		}
		return inner(c)
	}
	h.entities = func(string, map[string]any) (string, error) { return tastingEntries, nil }
	return h
}

// TestExperienceHoldOwnTimesOnly: only the experience's times and weekdays are
// taken (the service's 19:00 is not), the service comes from the experience.
func TestExperienceHoldOwnTimesOnly(t *testing.T) {
	h := expHold(t)
	res, err := hold(holdRequest{Date: "2027-01-15", Time: "19:30", Party: 2, Exp: "tasting", ServiceID: 99})
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	a := holdCalls(h)[0].args
	if a[0] != int64(1) || a[4] != "2027-01-15T19:30:00Z" || a[5] != "2027-01-15T21:30:00Z" {
		t.Errorf("args = %#v", a[:8])
	}
	if a[14] != "prepaid" || *a[16].(*int64) != 4 || a[17] != "Tasting" || a[18] != int64(8500) || a[19] != int64(17000) {
		t.Errorf("plan args = %#v", a[14:])
	}
	// The service's own 19:00 is not an experience time; nor is another weekday.
	for name, r := range map[string]holdRequest{
		"service time": {Date: "2027-01-15", Time: "19:00", Party: 2, Exp: "tasting"},
		"other day":    {Date: "2027-01-16", Time: "19:30", Party: 2, Exp: "tasting"},
	} {
		h := expHold(t)
		if res, err := hold(r); err != nil || res.Status != "invalid" || len(holdCalls(h)) != 0 {
			t.Errorf("%s: %+v, %v", name, res, err)
		}
	}
}

func TestExperienceGuestBounds(t *testing.T) {
	for party, want := range map[int]string{1: "invalid", 2: "held", 4: "held", 5: "invalid"} {
		expHold(t)
		res, err := hold(holdRequest{Date: "2027-01-15", Time: "19:30", Party: party, Exp: "tasting"})
		if err != nil || res.Status != want {
			t.Errorf("party %d: %+v, %v, want %s", party, res, err, want)
		}
	}
	// An unknown or unpublished code is invalid, and no rules are read.
	h := expHold(t)
	h.entities = func(string, map[string]any) (string, error) { return `{"items":[],"next_cursor":null}`, nil }
	if res, _ := hold(holdRequest{Date: "2027-01-15", Time: "19:30", Party: 2, Exp: "tasting"}); res.Status != "invalid" {
		t.Errorf("no entry: %+v", res)
	}
}

// TestHoldLostRaceTriesNextCandidate: a lost race on the first table moves on to the second.
func TestHoldLostRaceTriesNextCandidate(t *testing.T) {
	h := holdHost(t, func(n int) (string, error) {
		if n == 1 {
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: new row for relation "tb_holds" violates check constraint "tb_holds_taken_chk"`}
		}
		return heldAnswer, nil
	})
	res, err := hold(goodReq)
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	calls := holdCalls(h)
	if len(calls) != 2 || calls[0].args[7] != "[11]" || calls[1].args[7] != "[12]" {
		t.Errorf("tables tried: %v", calls)
	}
}

func TestHoldAllCandidatesLost(t *testing.T) {
	lost := &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: violates check constraint "tb_holds_taken_chk"`}
	holdHost(t, func(int) (string, error) { return "", lost })
	res, err := hold(goodReq)
	if err != nil || res.Status != "unavailable" {
		t.Errorf("hold = %+v, %v", res, err)
	}
}

// TestHoldOtherErrorIsReturned: only a lost race is retried.
func TestHoldOtherErrorIsReturned(t *testing.T) {
	h := holdHost(t, func(int) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	})
	if _, err := hold(goodReq); err == nil {
		t.Error("a host error was swallowed")
	}
	if n := len(holdCalls(h)); n != 1 {
		t.Errorf("%d attempts after a non-race error", n)
	}
}

func TestHoldInvalid(t *testing.T) {
	for name, r := range map[string]holdRequest{
		"bad date":      {Date: "2027-02-30", Time: "19:00", Party: 2, ServiceID: 1},
		"party zero":    {Date: "2027-01-15", Time: "19:00", Party: 0, ServiceID: 1},
		"party over":    {Date: "2027-01-15", Time: "19:00", Party: 9, ServiceID: 1},
		"no service":    {Date: "2027-01-15", Time: "19:00", Party: 2},
		"not a seating": {Date: "2027-01-15", Time: "19:07", Party: 2, ServiceID: 1},
	} {
		h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
		res, err := hold(r)
		if err != nil || res.Status != "invalid" {
			t.Errorf("%s: %+v, %v", name, res, err)
		}
		if n := len(holdCalls(h)); n != 0 {
			t.Errorf("%s: %d hold statements", name, n)
		}
	}
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	if res, _ := hold(holdRequest{Date: "2027-01-15", Time: "19:00", Party: 2, ServiceID: 99}); res.Status != "unavailable" {
		t.Errorf("unknown service: %+v", res)
	}
	if n := len(holdCalls(h)); n != 0 {
		t.Errorf("unknown service ran %d hold statements", n)
	}
}

func TestHoldBusyAtCap(t *testing.T) {
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb((SELECT count(*) FROM tb_holds") {
			return `true`, nil
		}
		return inner(c)
	}
	res, err := hold(goodReq)
	if err != nil || res.Status != "busy" || len(holdCalls(h)) != 0 {
		t.Errorf("hold = %+v, %v", res, err)
	}
}

// TestRunHoldDedupe: duplicate table ids and cells are sent once, sorted.
func TestRunHoldDedupe(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return heldAnswer, nil }
	c := time.Date(2027, 1, 15, 19, 0, 0, 0, time.UTC)
	_, err := runHold(holdArgs{Svc: service{ID: 1, Name: "Dinner"}, Start: c, Dwell: time.Hour, Party: 2,
		Tables: []int64{12, 11, 12}, Cells: []time.Time{c, c, c.Add(cellLen)}, HoldMin: 10})
	if err != nil {
		t.Fatal(err)
	}
	a := h.calls[0].args
	if a[7] != "[11,12]" || a[8] != `["2027-01-15T19:00:00Z","2027-01-15T19:15:00Z"]` {
		t.Errorf("tables %v cells %v", a[7], a[8])
	}
	// No tables (covers mode) is an empty array, never null.
	_, _ = runHold(holdArgs{Svc: service{ID: 1}, Start: c, Dwell: time.Hour, Party: 2, Cells: []time.Time{c}})
	if h.calls[1].args[7] != "[]" {
		t.Errorf("empty tables = %v", h.calls[1].args[7])
	}
}

// deskHost is holdHost with another availability answer.
func deskHost(t *testing.T, doc string) *fakeHost {
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH svc AS") {
			return doc, nil
		}
		return inner(c)
	}
	return h
}

func callsWith(h *fakeHost, prefix string) int {
	n := 0
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, prefix) {
			n++
		}
	}
	return n
}

// TestDeskHoldInsideCutoff: the desk seats a party the cut-off keeps from the
// web, takes no deposit and neither checks the busy cap nor reads the rules.
func TestDeskHoldInsideCutoff(t *testing.T) {
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	setNow(t, time.Date(2027, 1, 10, 18, 30, 0, 0, time.UTC))
	r := holdRequest{Date: "2027-01-10", Time: "19:00", Party: 2, ServiceID: 1}
	if res, err := hold(r); err != nil || res.Status != "unavailable" {
		t.Fatalf("online hold inside the cut-off = %+v, %v", res, err)
	}
	h.calls = nil
	res, err := holdWith(r, holdOpts{Desk: true})
	if err != nil || res.Status != "held" {
		t.Fatalf("desk hold = %+v, %v", res, err)
	}
	if n := callsWith(h, "SELECT to_jsonb((SELECT count(*) FROM tb_holds") + callsWith(h, "SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'priority'"); n != 0 {
		t.Errorf("desk hold ran %d busy or rules reads", n)
	}
	a := holdCalls(h)[0].args
	if a[12] != noLimit || a[13] != noLimit || a[14] != "none" || a[18] != int64(0) || a[19] != int64(0) {
		t.Errorf("desk caps and plan = %#v", a[12:])
	}
}

// TestDeskHoldStartRules: any quarter-hour of the service from the current
// cell on; not earlier, not off the grid, not outside the service.
func TestDeskHoldStartRules(t *testing.T) {
	setup := func() {
		holdHost(t, func(int) (string, error) { return heldAnswer, nil })
		setNow(t, time.Date(2027, 1, 10, 19, 20, 0, 0, time.UTC))
	}
	for name, tc := range map[string]struct{ time, want string }{
		"current cell":  {"19:15", "held"},
		"later":         {"20:45", "held"},
		"earlier cell":  {"19:00", "invalid"},
		"off the grid":  {"19:20", "invalid"},
		"after service": {"21:15", "invalid"},
	} {
		setup()
		res, err := holdWith(holdRequest{Date: "2027-01-10", Time: tc.time, Party: 2, ServiceID: 1}, holdOpts{Desk: true})
		if err != nil || res.Status != tc.want {
			t.Errorf("%s: %+v, %v, want %s", name, res, err, tc.want)
		}
	}
	setup()
	if res, _ := holdWith(holdRequest{Date: "2027-01-09", Time: "19:00", Party: 2, ServiceID: 1}, holdOpts{Desk: true}); res.Status != "invalid" {
		t.Errorf("yesterday: %+v", res)
	}
}

// TestDeskHoldPartyAndExperience: the online party max does not bind the desk,
// 99 does; an experience is never a desk entry.
func TestDeskHoldPartyAndExperience(t *testing.T) {
	holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	big := `{"services":[{"id":1,"name":"Dinner","first":"19:00","last":"21:00","turn":[90,90,120,150],"pace":0,"mode":"tables","covers_cap":null,"walkin":0,"confirm_text":""}],
"areas":[{"id":7,"name":"Inside","code":"inside"}],"tables":[{"id":11,"label":"Long","area_id":7,"min_seats":2,"max_seats":99}],"combos":[],"claims":[],"counts":[],"self":null}`
	deskHost(t, big)
	r := holdRequest{Date: "2027-01-15", Time: "19:00", Party: 12, ServiceID: 1}
	if res, _ := hold(r); res.Status != "invalid" {
		t.Errorf("online party 12: %+v", res)
	}
	if res, err := holdWith(r, holdOpts{Desk: true}); err != nil || res.Status != "held" {
		t.Errorf("desk party 12: %+v, %v", res, err)
	}
	r.Party = 100
	if res, _ := holdWith(r, holdOpts{Desk: true}); res.Status != "invalid" {
		t.Errorf("desk party 100: %+v", res)
	}
	r.Party, r.Exp = 2, "tasting"
	if res, _ := holdWith(r, holdOpts{Desk: true}); res.Status != "invalid" {
		t.Errorf("desk experience: %+v", res)
	}
}

// TestDeskHoldCaps: the desk ignores the walk-in share and pacing, not the
// full covers cap.
func TestDeskHoldCaps(t *testing.T) {
	cell := time.Date(2027, 1, 15, 19, 0, 0, 0, time.UTC).Unix()
	tables := `{"services":[{"id":1,"name":"Dinner","first":"19:00","last":"21:00","turn":[90,90,120,150],"pace":2,"mode":"tables","covers_cap":null,"walkin":50,"confirm_text":""}],
"areas":[{"id":7,"name":"Inside","code":"inside"}],"tables":[{"id":11,"label":"T1","area_id":7,"min_seats":2,"max_seats":4},{"id":12,"label":"T2","area_id":7,"min_seats":2,"max_seats":4}],
"combos":[],"claims":[],"counts":[],"self":null}`
	deskHost(t, tables)
	r := holdRequest{Date: "2027-01-15", Time: "19:00", Party: 3, ServiceID: 1}
	if res, _ := hold(r); res.Status != "unavailable" {
		t.Errorf("online party 3 over pacing 2: %+v", res)
	}
	if res, err := holdWith(r, holdOpts{Desk: true}); err != nil || res.Status != "held" {
		t.Errorf("desk over pacing and walk-in share: %+v, %v", res, err)
	}
	covers := `{"services":[{"id":1,"name":"Dinner","first":"19:00","last":"21:00","turn":[90,90,120,150],"pace":0,"mode":"covers","covers_cap":10,"walkin":50,"confirm_text":""}],
"areas":[],"tables":[],"combos":[],"claims":[],"counts":[{"service_id":1,"slot":` + strconv.FormatInt(cell, 10) + `,"covers":8,"arrivals":8}],"self":null}`
	deskHost(t, covers)
	r.Party = 3
	if res, _ := holdWith(r, holdOpts{Desk: true}); res.Status != "unavailable" {
		t.Errorf("desk past the full cap (8 + 3 > 10): %+v", res)
	}
	r.Party = 2
	if res, err := holdWith(r, holdOpts{Desk: true}); err != nil || res.Status != "held" {
		t.Errorf("desk up to the full cap (8 + 2): %+v, %v", res, err)
	}
	r.Party = 1
	if res, _ := hold(r); res.Status != "unavailable" {
		t.Errorf("online keeps the walk-in share: %+v", res)
	}
}

// TestDeskHoldTablesRestrict: the table set must be the offered one.
func TestDeskHoldTablesRestrict(t *testing.T) {
	h := holdHost(t, func(int) (string, error) { return heldAnswer, nil })
	res, err := holdWith(goodReq, holdOpts{Desk: true, Tables: []int64{12}})
	if err != nil || res.Status != "held" {
		t.Fatalf("hold T2 = %+v, %v", res, err)
	}
	if a := holdCalls(h)[0].args; a[7] != "[12]" {
		t.Errorf("tables = %v, want [12]", a[7])
	}
	for name, tables := range map[string][]int64{"unknown": {99}, "no such combination": {11, 12}} {
		if res, _ := holdWith(goodReq, holdOpts{Desk: true, Tables: tables}); res.Status != "unavailable" {
			t.Errorf("%s: %+v", name, res)
		}
	}
}

// TestDeskHoldRespectsAreaHolds: a table in an area held for a private
// enquiry answers area_held; the online hold never reads the held keys.
func TestDeskHoldRespectsAreaHolds(t *testing.T) {
	held := strings.Replace(holdDoc, `"self":null}`, `"self":null,"held":{"all":false,"tables":[21,22],"services":[]}}`, 1)
	h := deskHost(t, held)
	if res, err := holdWith(goodReq, holdOpts{Desk: true, Tables: []int64{21}}); err != nil || res.Status != "area_held" {
		t.Errorf("desk in a held area = %+v, %v", res, err)
	}
	if n := len(holdCalls(h)); n != 0 {
		t.Errorf("area_held ran %d hold statements", n)
	}
	if res, err := hold(goodReq); err != nil || res.Status != "held" {
		t.Errorf("online hold with the same doc = %+v, %v", res, err)
	}
	if res, _ := holdWith(goodReq, holdOpts{Desk: true, Tables: []int64{11}}); res.Status != "held" {
		t.Errorf("desk on a free table = %+v", res)
	}
	// An exclusive space closes the covers-mode services: the doc has none.
	gone := `{"services":[],"areas":[],"tables":[],"combos":[],"claims":[],"counts":[],"self":null,"held":{"all":true,"tables":[],"services":[1]}}`
	deskHost(t, gone)
	if res, _ := holdWith(goodReq, holdOpts{Desk: true}); res.Status != "area_held" {
		t.Errorf("desk on a covers service under an all-areas hold = %+v", res)
	}
	if res, _ := hold(goodReq); res.Status != "unavailable" {
		t.Errorf("online hold under it = %+v", res)
	}
}

// TestBlockedTableNeverCandidate: a block is a claimed cell to the day view.
func TestBlockedTableNeverCandidate(t *testing.T) {
	var doc availabilityDoc
	if err := json.Unmarshal([]byte(holdDoc), &doc); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2027, 1, 15, 19, 0, 0, 0, time.UTC)
	for _, c := range cells(start, 90*time.Minute) {
		doc.Claims = append(doc.Claims, struct {
			TableID int64   `json:"table_id"`
			Cells   []int64 `json:"cells"`
		}{11, []int64{c.Unix()}})
	}
	v := buildDayView(civilDate{2027, 1, 15}, doc)
	got := v.candidates(v.Services[0], start, 2, "")
	if len(got) != 1 || got[0][0] != 12 {
		t.Errorf("candidates = %v, want only table 12", got)
	}
}

// TestBlockedTablePG: a block closes the cells it overlaps for its table,
// the cell before and after stay open, and online holds skip the table.
func TestBlockedTablePG(t *testing.T) {
	e := openPG(t)
	seedVenue(t, e, 2)
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	var tid int64
	if err := dbJSON(`SELECT to_jsonb(min(id)) FROM tb_tables`, &tid); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO tb_table_blocks (table_id, starts_at, ends_at, reason) VALUES ($1, $2, $3, 'Repair')`,
		tid, "2027-01-15T19:30:00Z", "2027-01-15T20:10:00Z")
	s := engSettings()
	v, err := loadDay(civilDate{2027, 1, 15}, s, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		h, m int
		want bool
	}{{19, 15, false}, {19, 30, true}, {19, 45, true}, {20, 0, true}, {20, 15, false}} {
		if got := v.Claimed[cellKey{tid, at(c.h, c.m).Unix()}]; got != c.want {
			t.Errorf("cell %02d:%02d blocked = %v, want %v", c.h, c.m, got, c.want)
		}
	}
	for _, o := range v.candidates(v.Services[0], at(19, 0), 2, "") {
		if o[0] == tid {
			t.Errorf("blocked table offered for 19:00..20:30: %v", o)
		}
	}
	if got := v.candidates(v.Services[0], at(20, 15), 2, ""); len(got) != 2 {
		t.Errorf("both tables are free from 20:15: %v", got)
	}
}

// TestPublicHoldHasNoDeskPath: the desk option is built in desk_*.go only.
func TestPublicHoldHasNoDeskPath(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := f.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "holds.go" {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "Desk: true") && !strings.HasPrefix(name, "desk_") {
			t.Errorf("%s builds a desk hold", name)
		}
		if strings.Contains(string(raw), "holdWith(") && !strings.HasPrefix(name, "desk_") {
			t.Errorf("%s calls holdWith", name)
		}
	}
	raw, err := os.ReadFile("routes_public.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "holdOpts") {
		t.Error("the public routes name holdOpts")
	}
}
