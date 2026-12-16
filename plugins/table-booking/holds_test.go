package main

import (
	"encoding/json"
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
