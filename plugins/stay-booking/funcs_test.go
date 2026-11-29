package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk/guest"
)

func searchDate(t *testing.T, arg string) string {
	t.Helper()
	out, err := guest.Handle(guest.FuncExport(funcSearchDate), []byte(arg))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestSearchDateFunc(t *testing.T) {
	h := newFakeHost(t)
	old := now
	t.Cleanup(func() { now = old })
	// 23:30 UTC on 31 Dec is already 1 January in Rome.
	now = func() time.Time { return time.Date(2027, 12, 31, 23, 30, 0, 0, time.UTC) }
	h.settings = `{"timezone":"Europe/Rome"}`
	if got := searchDate(t, `["0"]`); got != "2028-01-01" {
		t.Errorf("today = %q", got)
	}
	if got := searchDate(t, `["1"]`); got != "2028-01-02" {
		t.Errorf("tomorrow = %q", got)
	}
	if got := searchDate(t, `[30]`); got != "2028-01-31" {
		t.Errorf("numeric offset = %q", got)
	}
	h.settings = `{}`
	if got := searchDate(t, `["365"]`); got != "2028-12-30" {
		t.Errorf("UTC +365 = %q", got)
	}
}

func TestSearchDateBadArgEmpty(t *testing.T) {
	h := newFakeHost(t)
	for _, arg := range []string{`[]`, `["x"]`, `["-1"]`, `["366"]`, `[null]`, `["1","2"]`, `[1.5]`, `[{"a":1}]`} {
		if got := searchDate(t, arg); got != "" {
			t.Errorf("%s = %q", arg, got)
		}
	}
	// A settings read that fails renders nothing.
	h.settings = `not json`
	if got := searchDate(t, `["0"]`); got != "" {
		t.Errorf("bad settings: %q", got)
	}
}

func TestBookingSearchSection(t *testing.T) {
	html := renderSection(t, "booking_search", map[string]any{"note": "Best rate here"})
	for _, want := range []string{
		`<form class="sb sb-search" method="get" action="/book">`,
		`name="checkin" value="2027-01-02"`, `name="checkout" value="2027-01-02"`,
		`name="adults"`, `<option value="2" selected>`, `name="children"`, `<option value="0" selected>`,
		`<button type="submit">Check availability</button>`, "<p>Best rate here</p>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	if strings.Contains(html, "<script") || strings.Contains(html, `name="rate"`) {
		t.Errorf("html = %s", html)
	}
	if h := renderSection(t, "booking_search", map[string]any{"rate": "summer-deal"}); !strings.Contains(h, `<input type="hidden" name="rate" value="summer-deal">`) {
		t.Errorf("hidden rate missing: %s", h)
	}
}
