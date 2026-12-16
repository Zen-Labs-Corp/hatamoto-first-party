package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func icsGet(token string) sdk.HTTPResponse {
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/ics/{token}", PathValues: map[string]string{"token": token}})
	return res
}

func TestICSUTCOnDSTDay(t *testing.T) {
	// Lisbon moves to summer time on 2027-03-28: 20:15 local is 19:15 UTC.
	start := time.Date(2027, 3, 28, 19, 15, 0, 0, time.UTC)
	b := bookingView{ID: 9, Ref: "TB-1001", Party: 4, Status: "confirmed", Seq: 2, StartsUnix: start.Unix(), EndsUnix: start.Add(2 * time.Hour).Unix()}
	out := writeICS(b, engineSettings{Venue: "Osteria Marea", Address: "1 Harbour Street, Lisbon"}, "example.com", time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC))
	for _, want := range []string{"BEGIN:VCALENDAR\r\n", "METHOD:PUBLISH\r\n", "UID:TB-1001-9@example.com\r\n", "DTSTAMP:20270301T100000Z\r\n",
		"DTSTART:20270328T191500Z\r\n", "DTEND:20270328T211500Z\r\n", "SUMMARY:Table for 4 at Osteria Marea\r\n",
		`LOCATION:1 Harbour Street\, Lisbon` + "\r\n", "SEQUENCE:2\r\n", "STATUS:CONFIRMED\r\n", "END:VCALENDAR\r\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("file lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "my-reservation") || strings.Contains(out, "http") {
		t.Error("the calendar file carries a link")
	}
	if strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Error("a bare line feed")
	}
	if !strings.Contains(writeICS(b, engineSettings{}, "", time.Now()), "@table-booking\r\n") {
		t.Error("no host fallback")
	}
}

func TestICSFoldAndEscape(t *testing.T) {
	if got := escapeText("a,b;c\\d\r\ne\nf"); got != `a\,b\;c\\d\ne\nf` {
		t.Errorf("escape = %q", got)
	}
	long := "SUMMARY:" + strings.Repeat("é", 80)
	for i, phys := range strings.Split(fold(long), "\r\n") {
		if len(phys) > 75 {
			t.Errorf("line %d is %d octets", i, len(phys))
		}
		if i > 0 && !strings.HasPrefix(phys, " ") {
			t.Errorf("continuation %d lacks its space", i)
		}
	}
	// Unfolded again it is the original, no rune cut.
	if got := strings.ReplaceAll(fold(long), "\r\n ", ""); got != long {
		t.Error("fold changed the content")
	}
	// A guest-controlled venue cannot add a property.
	out := writeICS(bookingView{ID: 1, Ref: "R", Party: 2, Status: "confirmed"}, engineSettings{Venue: "X\r\nATTENDEE:mailto:evil@example.com"}, "h", time.Now())
	if strings.Contains(out, "\r\nATTENDEE") {
		t.Error("a control character split a line")
	}
}

func TestICSWrongTokenSame404(t *testing.T) {
	h := newFlowHost(t, nil)
	tok := strings.Repeat("c", 32)
	var want sdk.HTTPResponse
	for name, booking := range map[string]string{"unknown": "null", "held": bookingJSON("held", ""), "expired": bookingJSON("expired", "")} {
		h.booking = booking
		res := icsGet(tok)
		if res.Status != http.StatusNotFound {
			t.Errorf("%s: %d", name, res.Status)
		}
		if want.Body == "" {
			want = res
		}
		if res.Body != want.Body || res.Headers["Content-Type"] != want.Headers["Content-Type"] {
			t.Errorf("%s answers differently: %+v", name, res)
		}
	}
	// Malformed tokens never reach the database.
	n := len(h.calls)
	for _, bad := range []string{"", "short", strings.Repeat("Z", 32), tok + "x"} {
		if res := icsGet(bad); res.Status != http.StatusNotFound || res.Body != want.Body {
			t.Errorf("%q: %+v", bad, res)
		}
	}
	if len(h.calls) != n {
		t.Error("a malformed token ran a statement")
	}
}

func TestICSServesAndCancelledStatus(t *testing.T) {
	h := newFlowHost(t, nil)
	h.booking = bookingJSON("confirmed", `,"seq":1`)
	res := icsGet(strings.Repeat("c", 32))
	if res.Status != http.StatusOK || res.Headers["Content-Type"] != "text/calendar; charset=utf-8" ||
		res.Headers["Content-Disposition"] != `attachment; filename="booking-TB-1001.ics"` || res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("response: %d %v", res.Status, res.Headers)
	}
	if !strings.Contains(res.Body, "STATUS:CONFIRMED") || !strings.Contains(res.Body, "@example.com") {
		t.Errorf("body: %s", res.Body)
	}
	h.booking = bookingJSON("cancelled", `,"seq":2`)
	if res := icsGet(strings.Repeat("c", 32)); res.Status != http.StatusOK || !strings.Contains(res.Body, "STATUS:CANCELLED") || !strings.Contains(res.Body, "SEQUENCE:2") {
		t.Errorf("cancelled: %d %s", res.Status, res.Body)
	}
}
