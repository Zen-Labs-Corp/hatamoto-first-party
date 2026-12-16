package main

import (
	"errors"
	"testing"
	"time"
)

const statsEntryID = "0b9c1f4e-3d2a-4c55-8a10-2f6b7e9d1a33"

func statsHost(t *testing.T) *fakeHost {
	campaign := `{"schema_slug":"campaign","name":"Roof","status":"published","path":"/campaigns/roof","attributes":{"goal_amount":10000,"goal_ends_on":"2027-03-01T00:00:00Z"}}`
	h := entityHost(t, map[string]string{"/campaigns/roof": campaign, statsEntryID: campaign,
		"0000aaaa-0000-0000-0000-000000000000": `{"schema_slug":"campaign","name":"Roof","status":"draft","path":"/campaigns/roof","attributes":{"goal_amount":1}}`})
	h.settings = `{"currency":"GBP","funds":[{"slug":"roof","label":"Roof repair"}]}`
	h.answer = func(call) (string, error) { return `{"raised":12345,"donors":7}`, nil }
	return h
}

func TestDesignationStatsEntryByPathAndID(t *testing.T) {
	h := statsHost(t)
	byPath, ok := designationStats("/campaigns/roof")
	if !ok || byPath.RaisedMinor != 12345 || byPath.Donors != 7 || byPath.GoalMinor != 1000000 || byPath.EndsOn != "2027-03-01" || byPath.Currency != "GBP" {
		t.Fatalf("by path: %+v, %v", byPath, ok)
	}
	c := h.dbCalls()[0]
	if len(c.args) != 3 || c.args[0] != "entry" || c.args[1] != "/campaigns/roof" || c.args[2] != "GBP" {
		t.Errorf("args %v", c.args)
	}
	assertGuardWords(t, statsSQL)
	statsCache = map[string]statsEntry{}
	if _, ok := designationStats(statsEntryID); !ok {
		t.Fatal("by id refused")
	}
	if c := h.dbCalls()[1]; c.args[1] != "/campaigns/roof" {
		t.Errorf("id keyed %v", c.args)
	}
}

func TestDesignationStatsFundAndRefusals(t *testing.T) {
	h := statsHost(t)
	if _, ok := designationStats("fund:roof"); !ok {
		t.Fatal("fund refused")
	}
	if c := h.dbCalls()[0]; c.args[0] != "fund" || c.args[1] != "roof" {
		t.Errorf("fund args %v", c.args)
	}
	for _, arg := range []string{"", "fund:nope", "0000aaaa-0000-0000-0000-000000000000", "/missing"} {
		if _, ok := designationStats(arg); ok {
			t.Errorf("%q accepted", arg)
		}
	}
}

func TestDesignationStatsCache(t *testing.T) {
	h := statsHost(t)
	orig := now
	t.Cleanup(func() { now = orig })
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return base }
	designationStats("/campaigns/roof")
	designationStats("/campaigns/roof")
	if n := len(h.dbCalls()); n != 1 {
		t.Fatalf("db calls inside 5 s: %d", n)
	}
	now = func() time.Time { return base.Add(6 * time.Second) }
	designationStats("/campaigns/roof")
	if n := len(h.dbCalls()); n != 2 {
		t.Fatalf("db calls after 6 s: %d", n)
	}
}

func TestStatsDBErrorRefused(t *testing.T) {
	h := statsHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if _, ok := designationStats("/campaigns/roof"); ok {
		t.Error("db error accepted")
	}
}

func TestDaysLeft(t *testing.T) {
	today := time.Date(2026, 12, 16, 23, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		end  string
		want int
		ok   bool
	}{{"2026-12-01", 0, true}, {"2026-12-16", 0, true}, {"2026-12-17", 1, true}, {"2027-01-16", 31, true}, {"", 0, false}, {"x", 0, false}} {
		if got, ok := daysLeft(c.end, today); got != c.want || ok != c.ok {
			t.Errorf("%q: %d, %v", c.end, got, ok)
		}
	}
}

func TestGoalMinorAndEndsOn(t *testing.T) {
	if got := goalMinor(map[string]any{"goal_amount": 10000.0}, "GBP"); got != 1000000 {
		t.Errorf("GBP %d", got)
	}
	if got := goalMinor(map[string]any{"goal_amount": 500.0}, "JPY"); got != 500 {
		t.Errorf("JPY %d", got)
	}
	for _, v := range []any{0.5, -3.0, "9", nil, 1e15} {
		if got := goalMinor(map[string]any{"goal_amount": v}, "GBP"); got != 0 {
			t.Errorf("%v gave %d", v, got)
		}
	}
	if endsOn(map[string]any{"goal_ends_on": "2027-02-30"}) != "" || endsOn(map[string]any{"goal_ends_on": 5}) != "" || endsOn(nil) != "" {
		t.Error("bad date accepted")
	}
}

func TestSiteToday(t *testing.T) {
	h := newFakeHost(t)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) }
	if got := siteToday().Format(dateInput); got != "2026-12-16" {
		t.Errorf("phase_denied: %s", got)
	}
	h.siteInfo = `{"time_zone":"Pacific/Auckland"}`
	if got := siteToday().Format(dateInput); got != "2026-12-17" {
		t.Errorf("Auckland: %s", got)
	}
	h.siteInfo = `{"time_zone":"Not/AZone"}`
	if got := siteToday().Format(dateInput); got != "2026-12-16" {
		t.Errorf("bad zone: %s", got)
	}
}
