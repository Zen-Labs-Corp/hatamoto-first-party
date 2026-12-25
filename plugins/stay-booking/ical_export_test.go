package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const exportGuestName = "Quill Featherstone"

// exportHost answers the export route's statements: stored is the token hash
// of the room type ("" for no link yet).
func exportHost(t *testing.T, stored string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Madrid"}`
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "ical_token_sha256 FROM stay_room_types"):
			return `{"hash":"` + stored + `"}`, nil
		case strings.Contains(c.sql, "generate_series"):
			return `[{"first":"2027-03-14","end":"2027-03-16"},{"first":"2027-03-20","end":"2027-03-21"}]`, nil
		}
		return "null", nil
	}
	return h
}

func exportReq(id, token string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: "GET", Pattern: routeICalExport, PathValues: map[string]string{"room_type": id}}
	if token != "" {
		r.Query = map[string][]string{"token": {token}}
	}
	return r
}

func TestICalExportRoute(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"
	h := exportHost(t, tokenHash(token))

	res, handled := servePublic(exportReq("courtyard", token))
	if !handled || res.Status != http.StatusOK {
		t.Fatalf("handled=%v status=%d body=%q", handled, res.Status, res.Body)
	}
	if res.Headers["Content-Type"] != "text/calendar; charset=utf-8" || res.Headers["Cache-Control"] != "private, no-store" ||
		res.Headers["Content-Disposition"] != `inline; filename="courtyard.ics"` {
		t.Errorf("headers = %v", res.Headers)
	}
	checkICS(t, res.Body)
	if n := strings.Count(res.Body, "BEGIN:VEVENT"); n != 2 {
		t.Errorf("%d events", n)
	}
	for _, s := range []string{exportGuestName, "@example", "mailto:", "+34"} {
		if strings.Contains(res.Body, s) {
			t.Errorf("body holds %q", s)
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, token) {
			t.Error("token logged")
		}
	}
	// The window is hotel-local: 2027-01-01 12:00Z, one day back, 365 ahead.
	var window []any
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "generate_series") {
			window = c.args
		}
	}
	if len(window) != 4 || window[0] != "courtyard" || window[1] != "2026-12-31" || window[2] != "2028-01-01" || window[3] != true {
		t.Errorf("window args = %v", window)
	}
}

func TestICalExportRefusals(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"
	cases := []struct {
		name, stored string
		req          sdk.HTTPRequest
	}{
		{"wrong token", tokenHash(token), exportReq("courtyard", "ffffffffffffffffffffffffffffffff")},
		{"missing token", tokenHash(token), exportReq("courtyard", "")},
		{"no link yet", "", exportReq("courtyard", token)},
		{"empty token without link", "", exportReq("courtyard", "")},
		{"ics suffix", tokenHash(token), exportReq("courtyard.ics", token)},
		{"odd id", tokenHash(token), exportReq("a/b", token)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			exportHost(t, c.stored)
			res, _ := servePublic(c.req)
			if res.Status != http.StatusNotFound || res.Body != "not found" {
				t.Errorf("status %d body %q", res.Status, res.Body)
			}
		})
	}
}

func TestICalExportSQL(t *testing.T) {
	for _, s := range []string{"ical_event_id IS NULL", "expires_at > now()", "c.last_night >= days.d"} {
		if !strings.Contains(exportRangesSQL, s) {
			t.Errorf("export SQL lacks %q", s)
		}
	}
	assertGuardWords(t, exportRangesSQL)
}

func TestICalNewExportToken(t *testing.T) {
	h := newFakeHost(t)
	tok, ok, err := newExportToken("courtyard")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if len(tok) != 32 || strings.Trim(tok, "0123456789abcdef") != "" {
		t.Errorf("token %q is not 32 hex characters", tok)
	}
	c := h.dbCalls()[0]
	if !strings.Contains(c.sql, "ical_token_sha256") || c.args[0] != "courtyard" || c.args[1] != tokenHash(tok) {
		t.Errorf("stored %v", c.args)
	}
	for _, a := range c.args {
		if a == tok {
			t.Error("clear token stored")
		}
	}
}

func TestICalExportPG(t *testing.T) {
	e := openPG(t)
	rt, _ := pgFixture(t, e, 2)
	u1 := count(t, e, `SELECT id FROM stay_units WHERE label = '101'`)
	u2 := count(t, e, `SELECT id FROM stay_units WHERE label = '102'`)
	booked := func(unit int64, night string) {
		seed(t, e, `INSERT INTO stay_nights (unit_id, night, booking_id) VALUES ($1, $2::date, 1)`, unit, night)
	}
	// 14: only unit 101 is booked and unit 102 holds an imported night: free for the channels.
	booked(u1, "2027-03-14")
	seed(t, e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail) VALUES ($1, 'booking', 'https://example.test/x', 'example.test', 'x')`, rt)
	seed(t, e, `INSERT INTO stay_ical_events (feed_id, uid, check_in, check_out) SELECT id, 'u1', '2027-03-14', '2027-03-15' FROM stay_ical_feeds`)
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, source, ical_event_id, expires_at) SELECT $1, '2027-03-14'::date, 'ical', id, 'infinity' FROM stay_ical_events`, u2)
	// 15: both units booked.
	booked(u1, "2027-03-15")
	booked(u2, "2027-03-15")
	// 20: a booking and a lapsed hold: free.
	booked(u1, "2027-03-20")
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, hold_id, expires_at) VALUES ($1, '2027-03-20', 1, now() - interval '1 hour')`, u2)
	// 22: a live hold and a booking: reserved.
	booked(u1, "2027-03-22")
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, hold_id, expires_at) VALUES ($1, '2027-03-22', 1, now() + interval '1 hour')`, u2)
	// 25-26: the whole hotel is closed.
	seed(t, e, `INSERT INTO stay_closed_dates (first_night, last_night, note) VALUES ('2027-03-25', '2027-03-26', 'works')`)

	got, err := exportRanges(rt, "2027-03-01", "2027-04-01", true)
	if err != nil {
		t.Fatal(err)
	}
	day := func(s string) time.Time { d, _ := time.Parse(dateLayout, s); return d }
	want := []nightRange{
		{day("2027-03-15"), day("2027-03-16")},
		{day("2027-03-22"), day("2027-03-23")},
		{day("2027-03-25"), day("2027-03-27")},
	}
	if len(got) != len(want) {
		t.Fatalf("ranges = %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].First.Equal(want[i].First) || !got[i].End.Equal(want[i].End) {
			t.Errorf("range %d = %v, want %v", i, got[i], want[i])
		}
	}

	// The window cuts the ranges.
	if got, _ = exportRanges(rt, "2027-03-26", "2027-04-01", true); len(got) != 1 || !got[0].First.Equal(day("2027-03-26")) {
		t.Errorf("windowed = %v", got)
	}

	// Through the route: the token created for the room type opens the file.
	tok, ok, err := newExportToken(rt)
	if err != nil || !ok {
		t.Fatalf("token: ok=%v err=%v", ok, err)
	}
	res := serveICalExport(exportReq(rt, tok))
	if res.Status != http.StatusOK {
		t.Fatalf("status %d: %s", res.Status, res.Body)
	}
	if strings.Contains(res.Body, "20270314") || strings.Contains(res.Body, "20270320") {
		t.Errorf("an imported or lapsed night is exported:\n%s", res.Body)
	}
	if res := serveICalExport(exportReq(rt, "nope")); res.Status != http.StatusNotFound {
		t.Errorf("wrong token status %d", res.Status)
	}
	if ok, _ := func() (bool, error) { _, ok, err := newExportToken("missing"); return ok, err }(); ok {
		t.Error("token for a missing room type")
	}
}
