package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPGICSRoute(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	e.settings = `{"timezone":"Europe/Berlin","studio_name":"Sample Studio"}`
	s := bookFixture(t, e, 5)
	id := addCustomer(t, e, true)
	b := mustBook(t, args(s, id))
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	get := func(tok string) (int, map[string]string, string) {
		res, err := serve(publicReq("GET", "/ics/{token}", map[string]string{"token": tok}, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		return res.Status, res.Headers, res.Body
	}
	tok := signID(key, "ics", b.BookingID)
	code, h, body := get(tok)
	if code != http.StatusOK || h["Content-Type"] != "text/calendar; charset=utf-8" || h["Cache-Control"] != "private, no-store" ||
		h["Content-Disposition"] != `attachment; filename="class-`+itoa(int(b.BookingID))+`.ics"` {
		t.Fatalf("%d %v", code, h)
	}
	for _, want := range []string{"STATUS:CONFIRMED", "TZID=Europe/Berlin", "LOCATION:Sample Studio\\, Room A", "UID:cb-" + itoa(int(b.BookingID)) + "@class-booking"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	// After a cancel the same link says CANCELLED.
	signedIn(t, e, id).post("/cancel", url.Values{"session": {itoa(int(s))}, "late": {"0"}})
	if _, _, body := get(tok); !strings.Contains(body, "STATUS:CANCELLED") || !strings.Contains(body, "SEQUENCE:1") {
		t.Errorf("after the cancel:\n%s", body)
	}
	// Everything else answers the same 404.
	other := signID(key, "ics", b.BookingID+1000)
	gone := addCustomer(t, e, true)
	s2 := seedSession(t, e, "c2", 5, nowPlusDays(3))
	b2 := mustBook(t, args(s2, gone))
	seed(t, e, `UPDATE cb_customers SET anonymised_at = now() WHERE id = $1`, gone)
	wrongKind := signID(key, "other", b.BookingID)
	var first string
	for name, tok := range map[string]string{"bad mac": tok[:len(tok)-1] + "0", "unknown id": other, "anonymised": signID(key, "ics", b2.BookingID), "other kind": wrongKind, "garbage": "x"} {
		code, h, body := get(tok)
		if code != http.StatusNotFound || h["Cache-Control"] != "private, no-store" {
			t.Errorf("%s: %d %v", name, code, h)
		}
		if first == "" {
			first = body
		}
		if body != first {
			t.Errorf("%s: body %q differs", name, body)
		}
	}
}

func nowPlusDays(n int) time.Time { return time.Now().AddDate(0, 0, n) }
