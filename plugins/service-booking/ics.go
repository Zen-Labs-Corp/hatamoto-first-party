package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	icsProdID    = "-//Hatamoto//service-booking//EN"
	icsUIDDomain = "service-booking.hatamoto" // when the site address is not known
	icsMaxOctets = 75
	icsDateTime  = "20060102T150405Z"
)

// escapeText escapes an iCalendar TEXT value: backslash, semicolon, comma and
// newlines; carriage returns are dropped.
func escapeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "")
	r := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, "\n", `\n`)
	return r.Replace(s)
}

// fold splits a content line into physical lines of at most 75 octets joined
// by CRLF and a space, never inside a UTF-8 sequence.
func fold(line string) string {
	if len(line) <= icsMaxOctets {
		return line
	}
	var b strings.Builder
	limit := icsMaxOctets
	size := 0
	for _, r := range line {
		n := utf8.RuneLen(r)
		if size+n > limit {
			b.WriteString("\r\n ")
			size = 0
			limit = icsMaxOctets - 1
		}
		b.WriteRune(r)
		size += n
	}
	return b.String()
}

// icsHost is the host part of UIDs: the site's host, or a fixed name when the
// site address is not known.
func icsHost(origin string) string {
	if u, err := url.Parse(origin); err == nil && u.Host != "" {
		return u.Host
	}
	return icsUIDDomain
}

// writeICS renders a booking as a calendar with CRLF line ends: one event for
// the visit, and one for each test visit that is confirmed. Times are UTC
// instants. The SEQUENCE is the move count, so a calendar that fetched the file
// before replaces its event after a move. The file carries no link to the
// booking: a calendar file is shared and synced, and a manage link would let
// its readers cancel. A cancelled booking is the same event with
// STATUS:CANCELLED.
func writeICS(b *flowBooking, set settings, host string, stamp time.Time) string {
	var out strings.Builder
	line := func(s string) {
		out.WriteString(fold(s))
		out.WriteString("\r\n")
	}
	status := "CONFIRMED"
	if b.Status == "cancelled" {
		status = "CANCELLED"
	}
	event := func(uid, summary, desc, where string, start, end time.Time) {
		line("BEGIN:VEVENT")
		line("UID:" + uid + "@" + host)
		line("SEQUENCE:" + strconv.Itoa(b.Moves))
		line("DTSTAMP:" + stamp.UTC().Format(icsDateTime))
		line("DTSTART:" + start.UTC().Format(icsDateTime))
		line("DTEND:" + end.UTC().Format(icsDateTime))
		line("SUMMARY:" + escapeText(summary))
		if where != "" {
			line("LOCATION:" + escapeText(mailText(where)))
		} else if set.Address != "" && b.Mode != modeVideo { // a video visit is not at the business
			line("LOCATION:" + escapeText(mailText(set.Address)))
		}
		line("DESCRIPTION:" + escapeText(desc))
		line("STATUS:" + status)
		line("END:VEVENT")
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:" + icsProdID)
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	desc := []string{"Booking " + mailText(b.Ref)}
	if b.StaffName != "" {
		desc = append(desc, "With "+mailText(b.StaffName))
	}
	start, end := b.start(), b.end()
	if b.hasWindow() { // the customer is promised the window, not the start
		start, end = parseUTC(b.WindowStart), parseUTC(b.WindowEnd)
	}
	event(b.Ref+"-"+strconv.FormatInt(b.ID, 10), mailText(serviceLabel(set, b)), strings.Join(desc, "\n"), b.where(), start, end)
	for _, t := range b.Tests {
		if t.Status != "confirmed" {
			continue
		}
		summary := "Test visit: " + mailText(t.Name)
		if set.DiscreetMessages {
			summary = discreetTitle(b)
		}
		event(b.Ref+"-"+strconv.FormatInt(b.ID, 10)+"-test-"+strconv.FormatInt(t.ID, 10), summary,
			"Booking "+mailText(b.Ref), "", parseUTC(t.StartsAt), parseUTC(t.EndsAt))
	}
	line("END:VCALENDAR")
	return out.String()
}
