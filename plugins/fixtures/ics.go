package main

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	icsMaxOctets = 75
	icsStamp     = "20060102T150405Z"
	// icsUIDHost is constant: plugin routes receive no host. The UID is the
	// match entry id, which never changes when a match moves.
	icsUIDHost = "fixtures.hatamoto"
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
	limit, size := icsMaxOctets, 0
	for _, r := range line {
		n := utf8.RuneLen(r)
		if size+n > limit {
			b.WriteString("\r\n ")
			size = 0
			limit = icsMaxOctets - 1 // the leading space counts
		}
		b.WriteRune(r)
		size += n
	}
	return b.String()
}

// icsStatus maps a match state to the event STATUS.
func icsStatus(state string) string {
	switch state {
	case "cancelled", "abandoned":
		return "CANCELLED"
	case "postponed":
		return "TENTATIVE"
	}
	return "CONFIRMED"
}

// writeFeed renders matches as one VCALENDAR with CRLF line ends. Times are
// UTC. SEQUENCE is the match version, so a client replaces the event when a
// match moves. A match without an entry id has no stable UID and is left out.
func writeFeed(name string, rows []pubMatch, stamp time.Time, dur time.Duration) string {
	var b strings.Builder
	line := func(s string) {
		b.WriteString(fold(s))
		b.WriteString("\r\n")
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Hatamoto//fixtures//EN")
	line("CALSCALE:GREGORIAN")
	line("X-WR-CALNAME:" + escapeText(name))
	for _, r := range rows {
		if r.EntityID == "" {
			continue
		}
		start := r.Kickoff.UTC()
		summary := r.Home.Name + " v " + r.Away.Name
		if r.State == "played" {
			if s := scoreText(r); s != "" {
				summary += " (" + s + ")"
			}
		}
		line("BEGIN:VEVENT")
		line("UID:" + r.EntityID + "@" + icsUIDHost)
		line("SEQUENCE:" + strconv.FormatInt(r.Version, 10))
		line("DTSTAMP:" + stamp.UTC().Format(icsStamp))
		line("DTSTART:" + start.Format(icsStamp))
		line("DTEND:" + start.Add(dur).Format(icsStamp))
		line("SUMMARY:" + escapeText(summary))
		if loc := firstNonEmpty(r.VenueText, r.VenueName); loc != "" {
			line("LOCATION:" + escapeText(loc))
		}
		line("STATUS:" + icsStatus(r.State))
		var desc []string
		if r.Competition != "" {
			desc = append(desc, r.Competition)
		}
		if r.Round > 0 {
			desc = append(desc, "Round "+strconv.Itoa(r.Round))
		}
		if len(desc) > 0 {
			line("DESCRIPTION:" + escapeText(strings.Join(desc, ", ")))
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return b.String()
}
