package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// icsIn is what the calendar file of one booked time says. It holds no
// holder name and no email.
type icsIn struct {
	UID, Summary, Location, Description string
	Start, End, Stamp                   time.Time
}

// serveTicketICS answers the calendar file of a slot ticket. It is opened with
// the same token as the ticket page; a forged, unknown, plain-event, inactive
// or cancelled-time ticket all get the same 404.
func serveTicketICS(tok string) sdk.HTTPResponse {
	code, t, _, _, ok := ticketContext(tok)
	if !ok || t.SlotID == 0 || t.Status != "active" {
		return notFound()
	}
	b, found, err := readSlotBooking(t.EventID, t.SlotID, loadSettings().SiteURL)
	if err != nil {
		return plain(http.StatusServiceUnavailable, laterError)
	}
	if !found || b.Facts.Status == "cancelled" {
		return notFound()
	}
	name := b.Entry.Name
	if name == "" {
		name = "Booking"
	}
	meet := b.Entry.Meet
	location := meet.Address
	if location == "" {
		location = meet.Name
	}
	desc := ticketURL(b.Origin, tok)
	if meet.Directions != "" {
		desc = meet.Directions + "\n" + desc
	}
	body := icsEvent(icsIn{
		UID:         fmt.Sprintf("%d-%s@event-tickets", t.SlotID, code[:16]),
		Start:       b.Facts.Starts,
		End:         b.Facts.Ends,
		Summary:     name,
		Location:    location,
		Description: desc,
		Stamp:       now(),
	})
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `attachment; filename="booking.ics"`,
		"Cache-Control":       "no-store, private",
	}, Body: body}
}

// icsEvent writes a calendar with one event: CRLF line ends, times in UTC,
// text escaped and lines folded as RFC 5545 asks.
func icsEvent(in icsIn) string {
	const stamp = "20060102T150405Z"
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//event-tickets//EN",
		"CALSCALE:GREGORIAN",
		"METHOD:PUBLISH",
		"BEGIN:VEVENT",
		"UID:" + in.UID,
		"DTSTAMP:" + in.Stamp.UTC().Format(stamp),
		"DTSTART:" + in.Start.UTC().Format(stamp),
		"DTEND:" + in.End.UTC().Format(stamp),
		"SUMMARY:" + icsEscape(in.Summary),
	}
	if in.Location != "" {
		lines = append(lines, "LOCATION:"+icsEscape(in.Location))
	}
	if in.Description != "" {
		lines = append(lines, "DESCRIPTION:"+icsEscape(in.Description))
	}
	lines = append(lines, "END:VEVENT", "END:VCALENDAR")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(icsFold(l))
	}
	return b.String()
}

// icsEscape escapes backslash, semicolon, comma and line breaks of a text value.
func icsEscape(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`, "\r", `\n`).Replace(s)
}

// icsFold ends line with CRLF and breaks it so no physical line is over 75
// octets, never inside a UTF-8 character; a continuation starts with a space.
func icsFold(line string) string {
	var b strings.Builder
	limit := 75
	for len(line) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		b.WriteString(line[:cut] + "\r\n ")
		line = line[cut:]
		limit = 74 // the leading space counts
	}
	return b.String() + line + "\r\n"
}
