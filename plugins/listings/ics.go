package main

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	icsProdID       = "-//Hatamoto//listings//EN"
	icsUIDDomain    = "listings.invalid"
	icsMaxOctets    = 75
	icsDateTime     = "20060102T150405Z"
	icsVisitMinutes = 30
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

// writeAppointmentICS renders one confirmed appointment as a calendar with one
// event of half an hour, CRLF line ends. It carries the entry name and address
// only, plus the kind id (bounded by kindRe) in the title: no link and no
// free text the enquirer typed.
func writeAppointmentICS(id int64, at time.Time, label, name, location string, stamp time.Time) string {
	var out strings.Builder
	line := func(s string) {
		out.WriteString(fold(s))
		out.WriteString("\r\n")
	}
	summary := label
	if name != "" {
		summary += ": " + name
	}
	start := at.UTC()
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:" + icsProdID)
	line("METHOD:PUBLISH")
	line("BEGIN:VEVENT")
	line("UID:enquiry-" + strconv.FormatInt(id, 10) + "@" + icsUIDDomain)
	line("DTSTAMP:" + stamp.UTC().Format(icsDateTime))
	line("DTSTART:" + start.Format(icsDateTime))
	line("DTEND:" + start.Add(icsVisitMinutes*time.Minute).Format(icsDateTime))
	line("SUMMARY:" + escapeText(summary))
	if location != "" {
		line("LOCATION:" + escapeText(location))
	}
	line("STATUS:CONFIRMED")
	line("END:VEVENT")
	line("END:VCALENDAR")
	return out.String()
}
