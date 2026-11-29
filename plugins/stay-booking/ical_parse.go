package main

import (
	"errors"
	"strings"
	"time"
)

// maxICalStays caps the events read from one feed, after past events are
// dropped. A feed above it is refused as a whole (errTooManyEvents): reading
// only part of it would release the nights of the events left out.
const maxICalStays = 2000

var errTooManyEvents = errors.New("too many events in the calendar")

// icalStay is one reservation read from an OTA calendar. CheckIn and CheckOut
// are hotel-local midnights; CheckOut is exclusive, so the nights are
// [CheckIn, CheckOut).
type icalStay struct {
	UID       string
	Summary   string
	CheckIn   time.Time
	CheckOut  time.Time
	Cancelled bool
}

// nights is the number of nights the stay covers.
func (s icalStay) nights() int {
	n := 0
	for d := s.CheckIn; d.Before(s.CheckOut); d = d.AddDate(0, 0, 1) {
		n++
	}
	return n
}

// icalProp is one unfolded content line.
type icalProp struct {
	name   string
	params map[string]string
	value  string
}

// parseICalStays reads the VEVENTs of an iCalendar body as stays. Dates are
// taken as-is for DATE values; date-times are converted to loc and their date
// is used. Events without UID or start, overrides of one date (RECURRENCE-ID),
// events with no night or a date before 1900 are skipped, and so are events that end on or
// before today (a YYYY-MM-DD hotel date). Alarms are ignored.
func parseICalStays(body string, loc *time.Location, today string) ([]icalStay, error) {
	if !strings.Contains(body, "BEGIN:VCALENDAR") {
		return nil, errors.New("not an iCalendar body")
	}
	var (
		out    []icalStay
		cur    []icalProp
		inside bool
		nested int
		kept   int
	)
	for _, line := range unfoldLines(body) {
		p, ok := parseICalLine(line)
		if !ok {
			continue
		}
		switch {
		case p.name == "BEGIN" && strings.EqualFold(p.value, "VEVENT"):
			inside, cur, nested = true, nil, 0
		case p.name == "END" && strings.EqualFold(p.value, "VEVENT"):
			if !inside {
				continue
			}
			inside = false
			if st, ok := stayFromProps(cur, loc); ok && st.CheckOut.Format(dateLayout) > today {
				if kept++; kept > maxICalStays {
					return nil, errTooManyEvents
				}
				out = append(out, st)
			}
		case !inside:
		case p.name == "BEGIN":
			nested++
		case p.name == "END":
			nested--
		case nested == 0:
			cur = append(cur, p)
		}
	}
	return out, nil
}

func stayFromProps(props []icalProp, loc *time.Location) (icalStay, bool) {
	var st icalStay
	var start, end icalProp
	var haveStart, haveEnd bool
	for _, p := range props {
		switch p.name {
		case "RECURRENCE-ID":
			return st, false
		case "UID":
			st.UID = strings.TrimSpace(p.value)
		case "SUMMARY":
			st.Summary = cleanText(unescapeText(p.value), 200)
		case "STATUS":
			st.Cancelled = strings.EqualFold(strings.TrimSpace(p.value), "CANCELLED")
		case "DTSTART":
			start, haveStart = p, true
		case "DTEND":
			end, haveEnd = p, true
		}
	}
	if st.UID == "" || !haveStart {
		return st, false
	}
	s, startDay, ok := parseICalDate(start, loc)
	if !ok {
		return st, false
	}
	st.CheckIn = s
	switch {
	case haveEnd:
		e, _, ok := parseICalDate(end, loc)
		if !ok {
			return st, false
		}
		st.CheckOut = e
	case startDay:
		st.CheckOut = s.AddDate(0, 0, 1)
	default:
		return st, false
	}
	if !st.CheckOut.After(st.CheckIn) || !plausibleYear(st.CheckIn) || !plausibleYear(st.CheckOut) {
		return st, false
	}
	return st, true
}

// plausibleYear refuses dates PostgreSQL cannot store (year 0000 parses here
// but not there) or that no booking calendar means: before 1900 or after 9999.
func plausibleYear(t time.Time) bool {
	return t.Year() >= 1900 && t.Year() <= 9999
}

// parseICalDate reads a DATE or DATE-TIME value as a hotel-local midnight.
// dateOnly reports a DATE value.
func parseICalDate(p icalProp, loc *time.Location) (day time.Time, dateOnly, ok bool) {
	v := strings.TrimSpace(p.value)
	var t time.Time
	var err error
	switch {
	case strings.EqualFold(p.params["VALUE"], "DATE") || len(v) == 8:
		t, err = time.Parse(icsDate, v)
		dateOnly = true
	case strings.HasSuffix(v, "Z"):
		t, err = time.Parse(icsDateTime, v)
		t = t.In(loc)
	default:
		zone := loc
		if name := p.params["TZID"]; name != "" {
			if l, e := time.LoadLocation(name); e == nil {
				zone = l
			}
		}
		t, err = time.ParseInLocation("20060102T150405", v, zone)
		t = t.In(loc)
	}
	if err != nil {
		return time.Time{}, false, false
	}
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc), dateOnly, true
}

// unfoldLines joins folded lines (a line that starts with a space or tab
// continues the one before).
func unfoldLines(body string) []string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	var out []string
	for _, l := range strings.Split(body, "\n") {
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(out) > 0 {
			out[len(out)-1] += l[1:]
			continue
		}
		out = append(out, l)
	}
	return out
}

// parseICalLine splits NAME;PARAM=v:value (a colon inside quotes does not end
// the name part).
func parseICalLine(line string) (icalProp, bool) {
	quoted, cut := false, -1
	for i := 0; i < len(line) && cut < 0; i++ {
		switch line[i] {
		case '"':
			quoted = !quoted
		case ':':
			if !quoted {
				cut = i
			}
		}
	}
	if cut <= 0 {
		return icalProp{}, false
	}
	head, value := line[:cut], line[cut+1:]
	parts := splitQuoted(head, ';')
	p := icalProp{name: strings.ToUpper(strings.TrimSpace(parts[0])), value: value}
	for _, kv := range parts[1:] {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if p.params == nil {
			p.params = map[string]string{}
		}
		p.params[strings.ToUpper(strings.TrimSpace(k))] = strings.Trim(v, `"`)
	}
	return p, p.name != ""
}

func splitQuoted(s string, sep byte) []string {
	var out []string
	quoted, from := false, 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"':
			quoted = !quoted
		case s[i] == sep && !quoted:
			out = append(out, s[from:i])
			from = i + 1
		}
	}
	return append(out, s[from:])
}

// unescapeText reverses escapeText (and accepts \N).
func unescapeText(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n', 'N':
			b.WriteByte('\n')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// cleanText drops control characters, turns tabs and newlines into spaces,
// trims and caps the result at n bytes.
func cleanText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = strings.ToValidUTF8(s[:n], "")
	}
	return s
}
