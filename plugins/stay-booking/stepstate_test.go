package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const testToday = "2027-01-01"

func TestStateFromQueryValidates(t *testing.T) {
	ok := map[string]string{"checkin": "2027-05-10", "checkout": "2027-05-13", "adults": "2", "children": "1"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range ok {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tok := strings.Repeat("a", 32) + "." + strings.Repeat("b", 32)
	cases := []struct {
		name    string
		m       map[string]string
		problem string
	}{
		{"fine", ok, ""},
		{"no dates", map[string]string{}, ""},
		{"today", with("checkin", "2027-01-01", "checkout", "2027-01-02"), ""},
		{"past", with("checkin", "2026-12-31", "checkout", "2027-01-02"), "dates"},
		{"not a date", with("checkin", "2027-13-40"), "dates"},
		{"only checkin", map[string]string{"checkin": "2027-05-10", "adults": "2"}, "dates"},
		{"zero nights", with("checkout", "2027-05-10"), "dates"},
		{"reversed", with("checkin", "2027-05-13", "checkout", "2027-05-10"), "dates"},
		{"30 nights", with("checkout", "2027-06-09"), ""},
		{"31 nights", with("checkout", "2027-06-10"), "dates"},
		{"far ahead", with("checkin", "2029-01-01", "checkout", "2029-01-03"), "dates"},
		{"adults 0", with("adults", "0"), "guests"},
		{"adults 9", with("adults", "9"), "guests"},
		{"adults text", with("adults", "two"), "guests"},
		{"no adults", map[string]string{"checkin": "2027-05-10", "checkout": "2027-05-13"}, "guests"},
		{"children 7", with("children", "7"), "guests"},
		{"children omitted", map[string]string{"checkin": "2027-05-10", "checkout": "2027-05-13", "adults": "1"}, ""},
		{"room ok", with("room", "0a1b2c3d-0000-4000-8000-000000000001"), ""},
		{"room bad", with("room", "x y"), "room"},
		{"rate ok", with("rate", "flex_2"), ""},
		{"rate bad", with("rate", "Flex"), "rate"},
		{"token ok", with("t", tok), ""},
		{"token bad", with("t", "nope"), ""},
		{"step ok", with("step", "taken"), ""},
		{"step unknown", with("step", "admin"), ""},
	}
	for _, c := range cases {
		s, got := stateFromQuery(c.m, testToday)
		if got != c.problem {
			t.Errorf("%s: problem %q, want %q", c.name, got, c.problem)
		}
		if c.problem != "" && s != (stepState{}) {
			t.Errorf("%s: state kept on a problem: %+v", c.name, s)
		}
	}
	s, _ := stateFromQuery(with("t", tok, "step", "pay", "rate", "flex"), testToday)
	if s.Token != tok || s.Step != "pay" || s.Rate != "flex" || s.Q.Adults != 2 || s.Q.Children != 1 {
		t.Errorf("state = %+v", s)
	}
	if s, _ := stateFromQuery(with("t", "nope", "step", "admin"), testToday); s.Token != "" || s.Step != "" {
		t.Errorf("bad token and step kept: %+v", s)
	}
}

func TestStateQueryDropsTamperFields(t *testing.T) {
	v := url.Values{"checkin": {"2027-05-10"}, "checkout": {"2027-05-13"}, "adults": {"2"}, "children": {"0"},
		"room": {"r1"}, "rate": {"flex"}, "price": {"1"}, "total": {"1"}, "offer": {"x"}, "extras": {"1"}, "extra": {"1"}}
	s, problem := stateFromForm(v, testToday)
	if problem != "" {
		t.Fatal(problem)
	}
	q := s.query()
	for _, bad := range []string{"price", "total", "offer", "extras", "extra"} {
		if _, ok := q[bad]; ok {
			t.Errorf("%s travelled on", bad)
		}
	}
	if got := q.Encode(); got != "adults=2&checkin=2027-05-10&checkout=2027-05-13&children=0&rate=flex&room=r1" {
		t.Errorf("query = %s", got)
	}
	if got := (stepState{Token: "t", Step: "pay"}).query().Encode(); got != "step=pay&t=t" {
		t.Errorf("token query = %s", got)
	}
}

func TestRateCodeForms(t *testing.T) {
	for code, want := range map[string]string{
		"flex": "", "non-refundable": "", "a_b-9": "", strings.Repeat("a", 40): "",
		"id.5": "rate", "Flex": "rate", strings.Repeat("a", 41): "rate", "a b": "rate", "a/b": "rate",
	} {
		_, got := stateFromQuery(map[string]string{"rate": code}, testToday)
		if got != want {
			t.Errorf("rate %q: problem %q, want %q", code, got, want)
		}
	}
}

func TestExtrasFromFormCap(t *testing.T) {
	v := url.Values{"extra": {"3", "3", "0", "-2", "x", "7", " 9"}}
	if got := extrasFromForm(v); len(got) != 2 || got[0] != 3 || got[1] != 7 {
		t.Errorf("extras = %v", got)
	}
	ids := make([]string, 30)
	for i := range ids {
		ids[i] = strconv.Itoa(i + 1)
	}
	if got := extrasFromForm(url.Values{"extra": ids}); len(got) != maxExtras {
		t.Errorf("cap: %d extras, want %d", len(got), maxExtras)
	}
	if got := extrasFromForm(url.Values{}); len(got) != 0 {
		t.Errorf("empty = %v", got)
	}
}
