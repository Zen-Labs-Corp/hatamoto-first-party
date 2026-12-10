package main

import (
	"strings"
	"testing"
	"time"
)

func TestAppointmentICS(t *testing.T) {
	at := time.Date(2027, 1, 14, 10, 30, 0, 0, time.FixedZone("x", 3600))
	out := writeAppointmentICS(9, at, "Viewing", "Flat 2, The Maltings", "1 High Street, Leeds, LS1 1AA", now())
	if !strings.HasSuffix(out, "END:VCALENDAR\r\n") || strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Errorf("line ends: %q", out)
	}
	for _, want := range []string{
		"BEGIN:VCALENDAR\r\n", "METHOD:PUBLISH\r\n", "UID:enquiry-9@listings.invalid\r\n",
		"DTSTAMP:20270101T120000Z\r\n", "DTSTART:20270114T093000Z\r\n", "DTEND:20270114T100000Z\r\n",
		`SUMMARY:Viewing: Flat 2\, The Maltings` + "\r\n", `LOCATION:1 High Street\, Leeds\, LS1 1AA` + "\r\n", "STATUS:CONFIRMED\r\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	if strings.Contains(out, "http") {
		t.Error("the file carries a link")
	}
}

func TestICSEscapeAndFold(t *testing.T) {
	if got := escapeText("a,b;c\\d\r\ne\nf\rg"); got != `a\,b\;c\\d\ne\nfg` {
		t.Errorf("escapeText = %q", got)
	}
	out := writeAppointmentICS(1, now(), "Viewing", strings.Repeat("é", 100), "", now())
	for _, l := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
		if len(l) > icsMaxOctets {
			t.Errorf("line of %d octets: %q", len(l), l)
		}
	}
	if strings.Contains(out, "LOCATION") {
		t.Error("empty location written")
	}
	if !strings.Contains(out, "\r\n é") {
		t.Error("long line not folded")
	}
}
