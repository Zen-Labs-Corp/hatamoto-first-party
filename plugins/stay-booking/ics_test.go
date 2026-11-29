package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func unfold(s string) string { return strings.ReplaceAll(s, "\r\n ", "") }

func TestFoldBoundaries(t *testing.T) {
	for _, unit := range []string{"a", "é", "日", "😀"} {
		for n := 1; n < 120; n++ {
			in := "SUMMARY:" + strings.Repeat(unit, n)
			out := fold(in)
			for _, l := range strings.Split(out, "\r\n") {
				if len(l) > 75 {
					t.Fatalf("%q x%d: line of %d octets", unit, n, len(l))
				}
				if !utf8.ValidString(l) {
					t.Fatalf("%q x%d: split inside a rune", unit, n)
				}
			}
			if unfold(out) != in {
				t.Fatalf("%q x%d: unfold differs", unit, n)
			}
			if strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
				t.Fatalf("bare LF")
			}
		}
	}
	if fold("short") != "short" {
		t.Fatal("short line changed")
	}
}

func icsBooking(mods ...string) bookingView {
	b := bookingView{ID: 4, Code: "AB-2345", Status: "confirmed", CheckIn: "2027-06-19", CheckOut: "2027-06-22"}
	for i := 0; i+1 < len(mods); i += 2 {
		if mods[i] == "status" {
			b.Status = mods[i+1]
		}
	}
	return b
}

func icsHotel() flowSettings {
	f := flowSettings{Base: defaultSettings(), Address: "Via Roma 1; Lucca"}
	f.Base.HotelName = "Casa Albero"
	return f
}

func TestICSGolden(t *testing.T) {
	stamp := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	got := writeStayICS(icsBooking(), icsHotel(), "Double", "https://hotel.example/my-booking?t=abc", stamp)
	want := strings.Join([]string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//Hatamoto//stay-booking//EN",
		"CALSCALE:GREGORIAN",
		"METHOD:PUBLISH",
		"BEGIN:VEVENT",
		"UID:AB-2345-4@stay-booking.hatamoto",
		"DTSTAMP:20270101T120000Z",
		"DTSTART;VALUE=DATE:20270619",
		"DTEND;VALUE=DATE:20270622",
		"SUMMARY:Casa Albero - Double",
		`LOCATION:Casa Albero\, Via Roma 1\; Lucca`,
		`DESCRIPTION:Booking AB-2345\nCheck-in from 15:00\, check-out by 11:00\nManage your booking: https://hotel.example/my-booking?t=abc`,
		"STATUS:CONFIRMED",
		"END:VEVENT",
		"END:VCALENDAR",
		"",
	}, "\r\n")
	if unfold(got) != want {
		t.Errorf("got\n%q\nwant\n%q", unfold(got), want)
	}
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Error("bare LF")
	}
	for _, l := range strings.Split(got, "\r\n") {
		if len(l) > 75 {
			t.Errorf("line of %d octets: %q", len(l), l)
		}
	}
}

func TestICSCancelledStatus(t *testing.T) {
	got := writeStayICS(icsBooking("status", "cancelled"), icsHotel(), "Double", "", time.Now())
	if !strings.Contains(got, "STATUS:CANCELLED\r\n") || strings.Contains(got, "STATUS:CONFIRMED") {
		t.Errorf("status: %q", got)
	}
	if !strings.Contains(got, "UID:AB-2345-4@stay-booking.hatamoto\r\n") {
		t.Error("the UID must stay the same so a calendar drops the event")
	}
	if strings.Contains(got, "Manage your booking") {
		t.Error("an empty manage link was printed")
	}
}

func icsRequest(token string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: http.MethodGet, Pattern: routeICS, Path: "/ics/" + token,
		PathValues: map[string]string{"token": token}}
}

func icsHost(t *testing.T, mods ...string) *flowHostT {
	h := flowHost(t)
	h.booking = strings.Replace(screen4Booking, `"status":"held",`, `"status":"confirmed","site_origin":"https://hotel.example",`, 1)
	for i := 0; i+1 < len(mods); i += 2 {
		h.booking = strings.Replace(h.booking, mods[i], mods[i+1], 1)
	}
	return h
}

func icsToken(kind string) string { return signCode(testKeyBytes(), kind, detailSecret) }

func TestICSRoute(t *testing.T) {
	icsHost(t)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		r := icsRequest(icsToken(kindICS))
		r.Method = method
		res, err := serve(r)
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("%s: %+v %v", method, res, err)
		}
		want := map[string]string{
			"Content-Type":        "text/calendar; charset=utf-8",
			"Content-Disposition": `attachment; filename="stay-AB-2345.ics"`,
			"Cache-Control":       "private, no-store",
		}
		if len(res.Headers) != len(want) {
			t.Errorf("headers = %v", res.Headers)
		}
		for k, v := range want {
			if res.Headers[k] != v {
				t.Errorf("%s = %q, want %q", k, res.Headers[k], v)
			}
		}
		body := unfold(res.Body)
		if !strings.HasPrefix(body, "BEGIN:VCALENDAR\r\n") || !strings.Contains(body, "SUMMARY:Double\r\n") ||
			!strings.Contains(body, "Manage your booking: https://hotel.example/my-booking?t=") {
			t.Errorf("body = %q", res.Body)
		}
	}
}

func TestICSFilenameKeepsCodeCharsOnly(t *testing.T) {
	icsHost(t, `"code":"AB-2345"`, `"code":"ab-23\"45/x"`)
	res, _ := serve(icsRequest(icsToken(kindICS)))
	if got := res.Headers["Content-Disposition"]; got != `attachment; filename="stay-AB-2345X.ics"` {
		t.Errorf("disposition = %q", got)
	}
}

func TestICSBadToken404(t *testing.T) {
	icsHost(t)
	good := icsToken(kindICS)
	tampered := good[:len(good)-1] + map[bool]string{true: "1", false: "0"}[good[len(good)-1] == '0']
	for name, tok := range map[string]string{
		"tampered":     tampered,
		"booking kind": icsToken(kindBooking), // the manage token must not open the file
		"empty":        "",
		"junk":         "../../etc/passwd",
	} {
		res, err := serve(icsRequest(tok))
		if err != nil || res.Status != http.StatusNotFound || res.Body != "not found" {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
	// The calendar token does not open the manage page either.
	if _, ok := bookingByToken(icsToken(kindICS), kindBooking); ok {
		t.Error("an ics token passed as a booking token")
	}
}

func TestICSUnconfirmedBooking404(t *testing.T) {
	for _, status := range []string{"held", "expired", "failed", "attention"} {
		icsHost(t, `"status":"confirmed"`, `"status":"`+status+`"`)
		if res, _ := serve(icsRequest(icsToken(kindICS))); res.Status != http.StatusNotFound {
			t.Errorf("%s: status %d", status, res.Status)
		}
	}
	icsHost(t, `"status":"confirmed"`, `"status":"cancelled"`)
	res, _ := serve(icsRequest(icsToken(kindICS)))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "STATUS:CANCELLED") {
		t.Errorf("cancelled: %d %q", res.Status, res.Body)
	}
}
