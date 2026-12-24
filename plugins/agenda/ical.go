package main

import (
	"strings"
	"time"
	"unicode/utf8"
)

const (
	icsProdID    = "-//Hatamoto//agenda//EN"
	icsUIDDomain = "agenda.hatamoto"
	icsMaxOctets = 75
	icsDateTime  = "20060102T150405Z"
)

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

// isAbsoluteURL reports an http or https URL with a host.
func isAbsoluteURL(s string) bool {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(s, "http://")
	}
	return ok && rest != "" && !strings.ContainsAny(s, " \r\n") && rest[0] != '/'
}

// writeCalendar renders rows as one VCALENDAR with CRLF line ends and UTC
// times. stamp is the DTSTAMP of rows without an update time.
func writeCalendar(rows []publicRow, loc *time.Location, stamp time.Time) string {
	var b strings.Builder
	line := func(s string) {
		b.WriteString(fold(s))
		b.WriteString("\r\n")
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:" + icsProdID)
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	for _, r := range rows {
		start, ok1 := localTime(r.Day, r.StartMin, loc)
		end, ok2 := localTime(r.Day, r.EndMin, loc)
		if !ok1 || !ok2 {
			continue
		}
		ds := stamp
		if u, err := time.Parse(time.RFC3339, r.UpdatedAt); err == nil {
			ds = u
		}
		line("BEGIN:VEVENT")
		line("UID:" + escapeText(r.EntryID) + "@" + icsUIDDomain)
		line("DTSTAMP:" + ds.UTC().Format(icsDateTime))
		line("DTSTART:" + start.UTC().Format(icsDateTime))
		line("DTEND:" + end.UTC().Format(icsDateTime))
		line("SUMMARY:" + escapeText(r.Title))
		if r.Room != "" {
			line("LOCATION:" + escapeText(r.Room))
		}
		if isAbsoluteURL(r.URL) {
			line("URL:" + r.URL)
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return b.String()
}
