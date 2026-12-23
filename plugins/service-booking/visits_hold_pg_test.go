package main

import (
	"net/url"
	"strings"
	"testing"
)

// visitForm is the hold form of a visit at the customer's address: window 0
// is "8am to 12pm" (the default windows, site time is UTC in these tests).
func visitForm(window, postcode, address, notes, ft string) url.Values {
	v := url.Values{"service": {"colour"}, "date": {"2027-01-15"}, "window": {window}, "postcode": {postcode},
		"address": {address}, "access_notes": {notes}, "ft": {ft}}
	return v
}

func visitSalon(t *testing.T) *pgEnvT {
	t.Helper()
	e := holdSalon(t)
	withAreas(t)
	travelService(t, e)
	return e
}

// A hold by window carries the visit data to the booking (ISC-6): the address,
// the postcode, the access notes and the window bounds, and the customer's
// pages name the window, never the assigned start.
func TestPGVisitHoldDetailsConfirm(t *testing.T) {
	e := visitSalon(t)
	hold := postHold(t, visitForm("0", "kf1 4rd", "12 Elm Road, Kelford", "Side gate", raceFormToken(t)))
	if hold.Path != pathDetails {
		t.Fatalf("hold = %s", hold)
	}
	if strings.Contains(hold.String(), "Elm") || strings.Contains(hold.String(), "KF1") {
		t.Errorf("the redirect carries visit data: %s", hold)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE starts_at = '2027-01-15T09:00:00Z' AND visit->>'postcode' = 'KF1 4RD'
      AND visit->>'address' = '12 Elm Road, Kelford' AND visit->>'access_notes' = 'Side gate'
      AND visit->>'window_start' = '2027-01-15T08:00:00Z' AND visit->>'window_end' = '2027-01-15T12:00:00Z'`); n != 1 {
		t.Fatal("the hold does not carry the visit data and the earliest start of the window")
	}
	tok := hold.Query().Get("t")
	page := renderPath(t, pathDetails, map[string]string{"t": tok})
	sum, _ := page.Content["summary"].(string)
	if !strings.HasPrefix(sum, "Fri 15 Jan, arrival 8am to 12pm.") || strings.Contains(sum, "09:00") {
		t.Errorf("summary = %q", sum)
	}
	done := postDetails(t, detailsForm(tok, nil))
	if done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed' AND location = 'at_customer' AND postcode = 'KF1 4RD'
      AND address = '12 Elm Road, Kelford' AND access_notes = 'Side gate'
      AND window_starts_at = '2027-01-15T08:00:00Z' AND window_ends_at = '2027-01-15T12:00:00Z' AND starts_at = '2027-01-15T09:00:00Z'`); n != 1 {
		t.Error("the booking does not carry the visit data")
	}
}

// Refusals write nothing: outside the areas, a made-up window, a start for a
// visit at the address, a window for a visit at the business, a short or long
// address.
func TestPGVisitHoldRefusals(t *testing.T) {
	e := visitSalon(t)
	step := func(v url.Values) string {
		t.Helper()
		u := postHold(t, v)
		if strings.Contains(u.RawQuery, "Elm") || strings.Contains(u.RawQuery, "gate") {
			t.Errorf("the redirect echoes the address: %s", u)
		}
		return u.Path + " " + u.Query().Get("step")
	}
	good := func() url.Values { return visitForm("0", "KF1 4RD", "12 Elm Road", "", raceFormToken(t)) }
	cases := map[string]func(v url.Values){
		"outside":      func(v url.Values) { v.Set("postcode", "KF9 1AB") },
		"no postcode":  func(v url.Values) { v.Del("postcode") },
		"window range": func(v url.Values) { v.Set("window", "9") },
		"window text":  func(v url.Values) { v.Set("window", "x") },
		"start used":   func(v url.Values) { v.Del("window"); v.Set("start", holdSlot) },
		"short":        func(v url.Values) { v.Set("address", "Elm") },
		"long":         func(v url.Values) { v.Set("address", strings.Repeat("a", 301)) },
		"long notes":   func(v url.Values) { v.Set("access_notes", strings.Repeat("a", 501)) },
		"business":     func(v url.Values) { v.Set("service", "cut") },
	}
	want := map[string]string{"outside": stepOutside, "no postcode": stepOutside, "window range": stepGone, "window text": stepGone, "start used": stepGone,
		"short": stepAddress, "long": stepAddress, "long notes": stepAddress, "business": stepGone}
	for name, mod := range cases {
		v := good()
		mod(v)
		if got := step(v); got != pathSlots+" "+want[name] {
			t.Errorf("%s: %s, want %s", name, got, want[name])
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`) + count(t, e, `SELECT count(*) FROM sbk_cells`); n != 0 {
		t.Errorf("a refused post wrote %d rows", n)
	}
}

// When the first start of the window is taken the hold falls through to the
// next free start and person, and a full window is refused as taken.
func TestPGVisitHoldFallsThrough(t *testing.T) {
	e := visitSalon(t)
	var starts []string
	for i := 0; i < 5; i++ {
		u := postHold(t, visitForm("0", "KF1 4RD", "12 Elm Road", "", raceFormToken(t)))
		if u.Path != pathDetails {
			if u.Query().Get("step") != stepTaken {
				t.Fatalf("hold %d = %s", i, u)
			}
			starts = append(starts, "taken")
			continue
		}
		starts = append(starts, "held")
	}
	t.Logf("results = %v", starts)
	rows := count(t, e, `SELECT count(*) FROM sbk_holds`)
	if rows != 4 || starts[4] != "taken" {
		t.Fatalf("%d holds, results %v; want 4 holds and the fifth taken", rows, starts)
	}
	for start, want := range map[string]int64{"2027-01-15T09:00:00Z": 2, "2027-01-15T11:45:00Z": 2} {
		if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE starts_at = $1::timestamptz`, start); n != want {
			t.Errorf("%d holds at %s, want %d", n, start, want)
		}
	}
}

// A basket that holds a visit at the customer's address with any other
// service is refused whatever the order, and writes nothing: the address,
// postcode and window checks are never skipped.
func TestPGVisitHoldRefusesMixedBasket(t *testing.T) {
	e := visitSalon(t)
	for _, order := range [][]string{{"cut", "colour"}, {"colour", "cut"}} {
		v := visitForm("0", "KF1 4RD", "12 Elm Road", "", raceFormToken(t))
		v["service"] = order
		u := postHold(t, v)
		if got := u.Path + " " + u.Query().Get("step"); got != pathSlots+" "+stepGone {
			t.Errorf("%v: %s, want %s %s", order, got, pathSlots, stepGone)
		}
		// the first service is the business one: a start, no window, no address
		w := url.Values{"service": order, "date": {"2027-01-15"}, "start": {holdSlot}, "ft": {raceFormToken(t)}}
		if u := postHold(t, w); u.Path != pathSlots || u.Query().Get("step") != stepGone {
			t.Errorf("%v with a start: %s", order, u)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`) + count(t, e, `SELECT count(*) FROM sbk_cells`); n != 0 {
		t.Errorf("a refused post wrote %d rows", n)
	}
}
