package main

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("GET /ics/{token}", serveICS) }

const (
	icsProdID    = "-//Hatamoto//table-booking//EN"
	icsUIDDomain = "table-booking"
	icsMaxOctets = 75
	icsDateTime  = "20060102T150405Z"
)

var icsNameRe = regexp.MustCompile(`[^A-Z0-9-]`)

// plainText trims s and turns control characters into spaces; keepLines lets
// line breaks and tabs stay. It is for every guest-supplied value that goes
// into a mail or a calendar file.
func plainText(s string, keepLines bool) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case keepLines && (r == '\n' || r == '\t'):
			return r
		case r == '\r' && keepLines:
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// escapeText escapes an iCalendar TEXT value: backslash, semicolon, comma and
// newlines; carriage returns are dropped.
func escapeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "")
	return strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, "\n", `\n`).Replace(s)
}

// fold splits a content line into physical lines of at most 75 octets joined
// by CRLF and a space, never inside a UTF-8 sequence.
func fold(line string) string {
	if len(line) <= icsMaxOctets {
		return line
	}
	var b strings.Builder
	limit, size := icsMaxOctets, 0
	for _, r := range line {
		n := utf8.RuneLen(r)
		if size+n > limit {
			b.WriteString("\r\n ")
			size, limit = 0, icsMaxOctets-1
		}
		b.WriteRune(r)
		size += n
	}
	return b.String()
}

// writeICS renders one booking as a calendar with one event, CRLF line ends.
// The times are UTC, so the file is right whatever zone the reader's calendar
// is in. It carries no link to the booking: a calendar file is shared and
// synced, and a manage link would let its readers cancel. A cancelled booking
// is the same event with STATUS:CANCELLED and a higher SEQUENCE, so a
// calendar that fetched it before drops it.
func writeICS(b bookingView, s engineSettings, host string, stamp time.Time) string {
	var out strings.Builder
	line := func(l string) {
		out.WriteString(fold(l))
		out.WriteString("\r\n")
	}
	venue := plainText(s.Venue, false)
	summary := "Table for " + strconv.Itoa(b.Party)
	if venue != "" {
		summary += " at " + venue
	}
	status := "CONFIRMED"
	if b.Status == "cancelled" {
		status = "CANCELLED"
	}
	if host == "" {
		host = icsUIDDomain
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:" + icsProdID)
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("BEGIN:VEVENT")
	line("UID:" + icsNameRe.ReplaceAllString(strings.ToUpper(b.Ref), "") + "-" + strconv.FormatInt(b.ID, 10) + "@" + host)
	line("DTSTAMP:" + stamp.UTC().Format(icsDateTime))
	line("DTSTART:" + b.Starts().Format(icsDateTime))
	line("DTEND:" + b.Ends().Format(icsDateTime))
	line("SUMMARY:" + escapeText(summary))
	if addr := plainText(s.Address, false); addr != "" {
		line("LOCATION:" + escapeText(addr))
	}
	line("DESCRIPTION:" + escapeText("Booking "+b.Ref))
	line("SEQUENCE:" + strconv.Itoa(b.Seq))
	line("STATUS:" + status)
	line("END:VEVENT")
	line("END:VCALENDAR")
	return out.String()
}

// serveICS is GET /ics/{token}: the calendar file of one booking. The token
// is the booking's calendar token, which cannot open the manage page.
// Anything wrong with the token, and a booking that never was confirmed,
// answers the same 404.
func serveICS(r sdk.HTTPRequest) sdk.HTTPResponse {
	b, ok := bookingByToken(r.PathValues["token"], "ics")
	if !ok || (b.Status != "confirmed" && b.Status != "cancelled") {
		return plain(http.StatusNotFound, "not found")
	}
	s, err := readEngineSettings()
	if err != nil {
		return plain(http.StatusNotFound, "not found")
	}
	host := ""
	if o := siteOrigin(); o != "" {
		host = strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://")
	}
	ref := icsNameRe.ReplaceAllString(strings.ToUpper(b.Ref), "")
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `attachment; filename="booking-` + ref + `.ics"`,
		"Cache-Control":       "private, no-store",
	}, Body: writeICS(*b, s, host, now())}
}
