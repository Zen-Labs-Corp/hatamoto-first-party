package main

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	icsProdID    = "-//Hatamoto//stay-booking//EN"
	icsUIDDomain = "stay-booking.hatamoto"
	icsMaxOctets = 75
	icsDateTime  = "20060102T150405Z"
	icsDate      = "20060102"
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

// icsDay is a YYYY-MM-DD date as the iCalendar DATE value. A date that does
// not parse gives "".
func icsDay(day string) string {
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		return ""
	}
	return d.Format(icsDate)
}

// writeStayICS renders one booking as a calendar with one all-day event, CRLF
// line ends. room is the room's name and manage the guest's manage link ("" for
// none). The end date is the check-out day, which iCalendar already treats as
// exclusive. A cancelled booking is the same event with STATUS:CANCELLED, so a
// calendar that fetched it before drops it.
func writeStayICS(b bookingView, hotel flowSettings, room, manage string, stamp time.Time) string {
	var out strings.Builder
	line := func(s string) {
		out.WriteString(fold(s))
		out.WriteString("\r\n")
	}
	name := plainText(hotel.Base.HotelName, false)
	summary := room
	if name != "" && room != "" {
		summary = name + " - " + room
	} else if name != "" {
		summary = name
	} else if room == "" {
		summary = "Your stay"
	}
	var where []string
	if name != "" {
		where = append(where, name)
	}
	if hotel.Address != "" {
		where = append(where, plainText(hotel.Address, false))
	}
	desc := []string{"Booking " + b.Code,
		"Check-in from " + hotel.Base.CheckinFrom + ", check-out by " + hotel.Base.CheckoutBy}
	if manage != "" {
		desc = append(desc, "Manage your booking: "+manage)
	}
	status := "CONFIRMED"
	if b.Status == "cancelled" {
		status = "CANCELLED"
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:" + icsProdID)
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("BEGIN:VEVENT")
	line("UID:" + b.Code + "-" + strconv.FormatInt(b.ID, 10) + "@" + icsUIDDomain)
	line("DTSTAMP:" + stamp.UTC().Format(icsDateTime))
	line("DTSTART;VALUE=DATE:" + icsDay(b.CheckIn))
	line("DTEND;VALUE=DATE:" + icsDay(b.CheckOut))
	line("SUMMARY:" + escapeText(summary))
	if len(where) > 0 {
		line("LOCATION:" + escapeText(strings.Join(where, ", ")))
	}
	line("DESCRIPTION:" + escapeText(strings.Join(desc, "\n")))
	line("STATUS:" + status)
	line("END:VEVENT")
	line("END:VCALENDAR")
	return out.String()
}
