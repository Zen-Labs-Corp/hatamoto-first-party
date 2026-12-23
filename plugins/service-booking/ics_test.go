package main

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// unfoldICS joins folded lines.
func unfoldICS(s string) string { return strings.ReplaceAll(s, "\r\n ", "") }

func icsSample() (*flowBooking, settings) {
	b := sampleBooking()
	b.Moves = 1
	b.Tests[0].Status, b.Tests[0].ID, b.Tests[0].EndsAt = "confirmed", 8, "2027-01-12T09:30:00Z"
	set := defaultSettings()
	set.Address = "1 High Street, Springfield"
	return b, set
}

// TestICSGolden compares with testdata/booking.ics; line ends there may be LF,
// the file is read as CRLF.
func TestICSGolden(t *testing.T) {
	b, set := icsSample()
	got := writeICS(b, set, "salon.example.test", time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	raw, err := os.ReadFile("testdata/booking.ics")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n", "\r\n")
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Error("bare LF")
	}
	for _, l := range strings.Split(got, "\r\n") {
		if len(l) > icsMaxOctets {
			t.Errorf("line of %d octets: %q", len(l), l)
		}
	}
	for _, leak := range []string{b.Secret, "my-appointment", "?t="} {
		if strings.Contains(unfoldICS(got), leak) {
			t.Errorf("the calendar file carries %q", leak)
		}
	}
}

func TestICSCancelledAndHeldTests(t *testing.T) {
	b, set := icsSample()
	b.Status = "cancelled"
	b.Tests = append(b.Tests, flowTest{ID: 9, Status: "held", Name: "Other test", StartsAt: "2027-01-13T09:00:00Z", EndsAt: "2027-01-13T09:30:00Z"})
	got := writeICS(b, set, "h", time.Now())
	if strings.Count(got, "STATUS:CANCELLED") != 2 || strings.Contains(got, "STATUS:CONFIRMED") {
		t.Errorf("status lines:\n%s", got)
	}
	if strings.Contains(got, "Other test") {
		t.Error("a held test is in the file")
	}
}

func TestFoldMultibyte(t *testing.T) {
	line := "SUMMARY:" + strings.Repeat("é", 60) // 2 octets each
	got := fold(line)
	parts := strings.Split(got, "\r\n")
	if len(parts) < 2 {
		t.Fatal("not folded")
	}
	for i, p := range parts {
		if len(p) > icsMaxOctets {
			t.Errorf("part %d has %d octets", i, len(p))
		}
		if i > 0 && !strings.HasPrefix(p, " ") {
			t.Errorf("part %d lacks the leading space", i)
		}
	}
	if unfoldICS(got) != line {
		t.Error("unfolded text differs")
	}
}

func TestEscapeText(t *testing.T) {
	if got := escapeText("a,b;c\\d\r\ne"); got != `a\,b\;c\\d\ne` {
		t.Errorf("got %q", got)
	}
}

// tampered changes the last character of a token.
func tampered(tok string) string {
	if strings.HasSuffix(tok, "0") {
		return tok[:len(tok)-1] + "1"
	}
	return tok[:len(tok)-1] + "0"
}

func icsReq(token string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: http.MethodGet, Pattern: routeICS, Path: "/ics/" + token, PathValues: map[string]string{"token": token}}
}

func TestPGICSRoute(t *testing.T) {
	e := manageSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `","address":"1 High Street, Springfield"}`
	tok, id := bookOnline(t, e, []string{"cut"}, "1", holdSlot, "ana@example.test", nil)
	key := mustKey(t)
	secret, _ := verifyToken(key, kindBooking, tok)
	icsTok := signCode(key, kindICS, secret)

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		r := icsReq(icsTok)
		r.Method = method
		res, err := serve(r)
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("%s: %d %q %v", method, res.Status, res.Body, err)
		}
		for k, v := range map[string]string{
			"Content-Type":  "text/calendar; charset=utf-8",
			"Cache-Control": "private, no-store",
		} {
			if res.Headers[k] != v {
				t.Errorf("%s = %q, want %q", k, res.Headers[k], v)
			}
		}
		if d := res.Headers["Content-Disposition"]; !strings.HasPrefix(d, `attachment; filename="appointment-SB-`) || !strings.HasSuffix(d, `.ics"`) {
			t.Errorf("disposition = %q", d)
		}
		body := unfoldICS(res.Body)
		for _, want := range []string{"BEGIN:VCALENDAR\r\n", "UID:", "@" + strings.TrimPrefix(testOrigin, "https://") + "\r\n",
			"SEQUENCE:0\r\n", "DTSTART:20270115T100000Z\r\n", "DTEND:20270115T110000Z\r\n", "SUMMARY:Cut\r\n", "STATUS:CONFIRMED\r\n",
			`LOCATION:1 High Street\, Springfield` + "\r\n"} {
			if !strings.Contains(body, want) {
				t.Errorf("file lacks %q:\n%s", want, body)
			}
		}
		for _, leak := range []string{tok, secret, "my-appointment"} {
			if strings.Contains(body, leak) {
				t.Errorf("the calendar file carries %q", leak)
			}
		}
	}

	// A bad token, a token of another kind and an unknown booking all answer the same.
	bad := map[string]string{
		"tampered":     tampered(icsTok),
		"booking kind": tok,
		"junk":         "nonsense",
		"unknown":      signCode(key, kindICS, strings.Repeat("0", 32)),
	}
	var first sdk.HTTPResponse
	for name, token := range bad {
		res, err := serve(icsReq(url.PathEscape(token)))
		if err != nil || res.Status != http.StatusNotFound || res.Body != "not found" {
			t.Errorf("%s: %d %q %v", name, res.Status, res.Body, err)
		}
		if first.Status == 0 {
			first = res
		} else if res.Body != first.Body || len(res.Headers) != len(first.Headers) {
			t.Errorf("%s answers differently", name)
		}
	}

	// A moved booking gives SEQUENCE:1 and the new time.
	postManage(t, routeMove, moveForm(tok, "2027-01-15T10:15:00Z"))
	res, _ := serve(icsReq(icsTok))
	if body := unfoldICS(res.Body); !strings.Contains(body, "SEQUENCE:1\r\n") || !strings.Contains(body, "DTSTART:20270115T101500Z\r\n") {
		t.Errorf("moved file:\n%s", res.Body)
	}

	// A cancelled booking is the same event, cancelled; a held one is a 404.
	postManage(t, routeCancel, url.Values{"t": {tok}})
	res, _ = serve(icsReq(icsTok))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "STATUS:CANCELLED\r\n") {
		t.Errorf("cancelled file: %d\n%s", res.Status, res.Body)
	}
	seed(t, e, `UPDATE sbk_bookings SET status = 'held' WHERE id = $1`, id)
	if res, _ := serve(icsReq(icsTok)); res.Status != http.StatusNotFound {
		t.Errorf("held booking: %d", res.Status)
	}
}

// A visit at the customer's address is the window in the calendar, with the
// customer's address as the place; its test visit stays at the business.
func TestICSVisitWindowAndAddress(t *testing.T) {
	b, set := icsSample()
	b.Location, b.Address, b.Postcode = locCustomer, "12 Elm Road, Kelford", "KF1 4RD"
	b.WindowStart, b.WindowEnd = "2027-01-15T08:00:00Z", "2027-01-15T12:00:00Z"
	got := unfoldICS(writeICS(b, set, "h", time.Now()))
	for _, want := range []string{"DTSTART:20270115T080000Z", "DTEND:20270115T120000Z", "LOCATION:12 Elm Road\\, Kelford\\, KF1 4RD"} {
		if !strings.Contains(got, want) {
			t.Errorf("file lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "DTSTART:20270115T100000Z") {
		t.Error("the assigned start is in the file")
	}
	if strings.Count(got, "LOCATION:1 High Street") != 1 {
		t.Errorf("the test visit lost the business address:\n%s", got)
	}
}
