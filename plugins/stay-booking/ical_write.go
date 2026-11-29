package main

import (
	"strings"
	"time"
)

// nightRange is a run of consecutive nights; End is exclusive (the check-out
// day), so the range covers [First, End).
type nightRange struct {
	First, End time.Time
}

// writeNightsCalendar renders the reserved nights of one room type as a
// calendar with one all-day "Reserved" event per range, CRLF line ends. It
// carries no guest data: the file is shared with channels.
func writeNightsCalendar(roomTypeID string, ranges []nightRange, stamp time.Time) string {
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
	for _, r := range ranges {
		line("BEGIN:VEVENT")
		line("UID:" + roomTypeID + "-" + r.First.Format(icsDate) + "@" + icsUIDDomain)
		line("DTSTAMP:" + stamp.UTC().Format(icsDateTime))
		line("DTSTART;VALUE=DATE:" + r.First.Format(icsDate))
		line("DTEND;VALUE=DATE:" + r.End.Format(icsDate))
		line("SUMMARY:Reserved")
		line("TRANSP:OPAQUE")
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return out.String()
}
