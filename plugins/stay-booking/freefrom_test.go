package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestFreeFromOneStatement(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"r1":"2027-05-14","r2":"2027-05-20"}`, nil }
	got, err := freeFrom([]string{"r1", "r2"}, adapterQuery())
	if err != nil || got["r1"] != "2027-05-14" || got["r2"] != "2027-05-20" {
		t.Fatalf("%+v %v", got, err)
	}
	c := assertOneStatement(t, h, "")
	for _, want := range []string{"generate_series(1, 60)", "stay_nights", "stay_closed_dates", "booking_id IS NOT NULL OR n.expires_at > now()"} {
		if !strings.Contains(c.sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	if len(c.args) != 3 || c.args[0] != "2027-05-10" || c.args[1] != "2027-05-13" || c.args[2] != `["r1","r2"]` {
		t.Errorf("args = %v", c.args)
	}
	if strings.Contains(c.sql, "r1") || strings.Contains(c.sql, "2027") {
		t.Error("input must travel as arguments")
	}
	assertGuardWords(t, c.sql)
}

func TestFreeFromCardText(t *testing.T) {
	out, h := bookPage(t, twoPlanCell, searchQuery)
	r2 := out.Blocks[0].Content["rooms"].([]map[string]any)[1]
	if r2["hint"] != "Free from 20 May." {
		t.Fatalf("r2 = %+v", r2)
	}
	href := r2["hint_href"].(string)
	for _, want := range []string{"checkin=2027-05-20", "checkout=2027-05-23", "adults=2"} {
		if !strings.Contains(href, want) {
			t.Errorf("hint_href %q lacks %q", href, want)
		}
	}
	if strings.Contains(href, "room=") {
		t.Errorf("hint_href keeps a room: %q", href)
	}
	html := renderSection(t, "stay_results", out.Blocks[0].Content)
	if !strings.Contains(html, "Free from 20 May.") || !strings.Contains(html, "Show those dates") {
		t.Errorf("html = %s", html)
	}
	// Exactly one hint query, and it names only the sold-out room.
	var hintCalls int
	for _, c := range h.calls {
		if strings.Contains(c.sql, "generate_series(1, 60)") {
			hintCalls++
			if c.args[2] != `["r2"]` {
				t.Errorf("hint asked for %v", c.args[2])
			}
		}
	}
	if hintCalls != 1 {
		t.Errorf("%d hint queries", hintCalls)
	}
}

func TestFreeFromNotAskedWhenEveryRoomIsFree(t *testing.T) {
	cell := strings.Replace(twoPlanCell, `"free_units":[]`, `"free_units":[13]`, 1)
	cell = strings.Replace(cell, `{"rate_plan_id":1,"room_type_id":"r2","adults":2,"cents":20000}`,
		`{"rate_plan_id":1,"room_type_id":"r2","adults":2,"cents":20000},{"rate_plan_id":2,"room_type_id":"r2","adults":2,"cents":20000}`, 1)
	out, h := bookPage(t, cell, searchQuery)
	for _, r := range out.Blocks[0].Content["rooms"].([]map[string]any) {
		if r["available"] != true {
			t.Fatalf("room not available: %+v", r)
		}
	}
	if len(h.calls) != 1 {
		t.Errorf("%d db calls, want only the availability read", len(h.calls))
	}
}

func TestFreeFromErrorOmitsHint(t *testing.T) {
	h := roomsHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "generate_series(1, 60)") {
			return "", lostRace
		}
		return twoPlanCell, nil
	}
	if _, err := freeFrom([]string{"r2"}, adapterQuery()); err == nil {
		t.Fatal("want the error from freeFrom")
	}
	out, err := pageFilter(sdk.PageContext{Path: pathBook, Query: searchQuery})
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "stay_results" {
		t.Fatalf("%+v %v", out, err)
	}
	r2 := out.Blocks[0].Content["rooms"].([]map[string]any)[1]
	if r2["hint"] != nil || r2["reason_text"] != "Not available for these dates." {
		t.Errorf("r2 = %+v", r2)
	}
}

func TestFreeFromShiftKeepsLength(t *testing.T) {
	q := shiftStay(stayQuery{CheckIn: "2027-05-30", CheckOut: "2027-06-02", Adults: 2}, "2027-06-10")
	if q.CheckIn != "2027-06-10" || q.CheckOut != "2027-06-13" || q.Adults != 2 {
		t.Errorf("q = %+v", q)
	}
}

// TestPGFreeFrom runs the statement on real Postgres: live nights and closed
// dates block an arrival.
func TestPGFreeFrom(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	seed(t, e, `INSERT INTO stay_room_types (id, slug, name, max_adults) VALUES ('rt-2', 'other', 'Other', 2)`)
	seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ('rt-2', '201')`)
	unit := count(t, e, `SELECT id FROM stay_units WHERE label = '101'`)
	// Wanted 2027-06-01..04. Unit 101: a booked night on 06-05, a live hold
	// on 06-08, closed 06-12..14.
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, booking_id) VALUES ($1, '2027-06-05', 1)`, unit)
	seed(t, e, `INSERT INTO stay_holds (code, unit_id, room_type_id, rate_plan_id, check_in, check_out, adults, expires_at, nights_held)
	  VALUES ('HOLD000001', $1, $2, $3, '2027-06-08', '2027-06-09', 2, now() + interval '1 hour', 1)`, unit, rt, plan)
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, hold_id, expires_at)
	  SELECT $1, '2027-06-08', id, now() + interval '1 hour' FROM stay_holds WHERE code = 'HOLD000001'`, unit)
	seed(t, e, `INSERT INTO stay_closed_dates (unit_id, first_night, last_night) VALUES ($1, '2027-06-12', '2027-06-14')`, unit)
	q := stayQuery{CheckIn: "2027-06-01", CheckOut: "2027-06-04", Adults: 2}
	got, err := freeFrom([]string{rt, "rt-2", "missing"}, q)
	if err != nil {
		t.Fatal(err)
	}
	// Arrival 06-02 needs the nights 06-02..04, all free.
	if got[rt] != "2027-06-02" || got["rt-2"] != "2027-06-02" || got["missing"] != "" {
		t.Errorf("got = %+v", got)
	}
	// Five nights: every arrival up to 06-14 meets the booked night, the hold
	// or the closed days.
	q = stayQuery{CheckIn: "2027-06-01", CheckOut: "2027-06-06", Adults: 2}
	got, err = freeFrom([]string{rt}, q)
	if err != nil || got[rt] != "2027-06-15" {
		t.Errorf("long stay: %+v %v", got, err)
	}
}
