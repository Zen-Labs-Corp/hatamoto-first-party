package main

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	icsProdID    = "-//Hatamoto//quotes//EN"
	icsUIDDomain = "quotes.hatamoto"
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

// feedEvent is one all-day event of the private calendar feed.
type feedEvent struct {
	ID       int64      `json:"id"`
	Resource string     `json:"resource"`
	Name     string     `json:"name"`
	Date     string     `json:"date"`
	State    string     `json:"state"`
	Customer string     `json:"customer"`
	Expires  *time.Time `json:"expires_at"`
}

// feedSummary is the title of an event: who and which resource.
func feedSummary(e feedEvent, loc *time.Location) string {
	where := e.Name
	if where == "" {
		where = e.Resource
	}
	who := ""
	if e.Customer != "" {
		who = " " + e.Customer
	}
	switch e.State {
	case "booked":
		if e.Customer == "" {
			return "Booked (" + where + ")"
		}
		return "Booked:" + who + " (" + where + ")"
	case "held":
		to := ""
		if e.Expires != nil {
			to = " to " + e.Expires.In(loc).Add(-time.Second).Format(dateLayout)
		}
		if e.Customer == "" {
			return "Held" + to + " (" + where + ")"
		}
		return "Held" + to + ":" + who + " (" + where + ")"
	case "covered":
		return "Blocked (" + where + ")"
	}
	return "Closed (" + where + ")"
}

// writeFeedICS renders the events as a calendar with one all-day event each,
// CRLF line ends. The end date is the next day, which iCalendar treats as
// exclusive. Events with a date that does not parse are left out.
func writeFeedICS(name string, events []feedEvent, stamp time.Time, loc *time.Location) string {
	var out strings.Builder
	line := func(s string) {
		out.WriteString(fold(s))
		out.WriteString("\r\n")
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:" + icsProdID)
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + escapeText(name))
	for _, e := range events {
		start := icsDay(e.Date)
		d, err := time.Parse(dateLayout, e.Date)
		if start == "" || err != nil {
			continue
		}
		line("BEGIN:VEVENT")
		line("UID:date-" + strconv.FormatInt(e.ID, 10) + "@" + icsUIDDomain)
		line("DTSTAMP:" + stamp.UTC().Format(icsDateTime))
		line("DTSTART;VALUE=DATE:" + start)
		line("DTEND;VALUE=DATE:" + d.AddDate(0, 0, 1).Format(icsDate))
		line("SUMMARY:" + escapeText(feedSummary(e, loc)))
		line("TRANSP:OPAQUE")
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return out.String()
}
