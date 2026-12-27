package main

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc("week_times", weekTimesFunc) }

const (
	weekDefaultHeading  = "This week"
	weekDefaultCategory = "services"
	weekDefaultLabel    = "More"
	weekMaxRows         = 60
)

// weekArgs are the section props after defaults: a missing (null) arg takes
// the default, an empty string stays empty.
type weekArgs struct {
	Heading, Category, Venue, LinkURL, LinkLabel string
	Days                                         int
}

// optString reads a JSON string argument; a missing, null or non-string
// argument gives def.
func optString(args []json.RawMessage, i int, def string) string {
	if i >= len(args) {
		return def
	}
	var s *string
	if json.Unmarshal(args[i], &s) != nil || s == nil {
		return def
	}
	return strings.TrimSpace(*s)
}

// weekDays reads 7, 14 or 28 from a number or a string; anything else is 7.
func weekDays(raw json.RawMessage) int {
	var n float64
	if json.Unmarshal(raw, &n) != nil {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return 7
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return 7
		}
		n = f
	}
	switch d := int(math.Round(n)); {
	case n != math.Round(n):
		return 7
	case d == 14 || d == 28:
		return d
	}
	return 7
}

// dropPartialDay removes the last day of a list that was cut after it, when
// that day goes on past the cut (its key is next, or "" when the cut is the
// query limit and so unknown). It keeps at least one day.
func dropPartialDay(list []weekEntry, next string) []weekEntry {
	last := list[len(list)-1].key
	if next != "" && next != last {
		return list
	}
	i := len(list)
	for i > 0 && list[i-1].key == last {
		i--
	}
	if i == 0 {
		return list
	}
	return list[:i]
}

// weekLinkURL keeps a relative path ("/x", not "//x" or with a backslash) or
// an http(s) URL.
func weekLinkURL(u string) string {
	if strings.Contains(u, `\`) {
		return ""
	}
	lower := strings.ToLower(u)
	switch {
	case strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//"),
		strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return u
	}
	return ""
}

// parseWeekArgs reads heading, category, days, venue, link_url, link_label.
func parseWeekArgs(args []json.RawMessage) weekArgs {
	a := weekArgs{
		Heading:  optString(args, 0, weekDefaultHeading),
		Category: optString(args, 1, weekDefaultCategory),
		Days:     7,
		Venue:    optString(args, 3, ""),
		LinkURL:  weekLinkURL(optString(args, 4, "")),
	}
	if len(args) > 2 {
		a.Days = weekDays(args[2])
	}
	if a.LinkURL != "" {
		a.LinkLabel = optString(args, 5, "")
		if a.LinkLabel == "" {
			a.LinkLabel = weekDefaultLabel
		}
	}
	return a
}

type weekRow struct {
	Time    string   `json:"time"`
	Title   string   `json:"title"`
	URL     string   `json:"url,omitempty"`
	Badges  []string `json:"badges,omitempty"`
	Venue   string   `json:"venue,omitempty"`
	Changed bool     `json:"changed,omitempty"`
	Status  string   `json:"status,omitempty"`
}

type weekDay struct {
	Label string    `json:"label"`
	Rows  []weekRow `json:"rows"`
}

type weekLink struct {
	URL   string `json:"url"`
	Label string `json:"label"`
}

type weekOut struct {
	Heading string    `json:"heading,omitempty"`
	Days    []weekDay `json:"days"`
	More    *weekLink `json:"more,omitempty"`
}

// weekTimesFunc is the template func `week_times heading category days venue
// link_url link_label`, which gives the occurrences of the next 7, 14 or 28
// days of one category as JSON, or `week_times list part [day row item]`,
// which gives one plain text value of a list it was given back (see
// weekPart). A plugin template has no fromJSON, so it calls the first form
// once into a variable and passes that string to every call of the second;
// the second reads nothing from the host, so a render reads the index once.
// Bad input falls back to the defaults and no rows give an empty string; only
// a database failure is an error, so that the host does not cache the page.
func weekTimesFunc(args []json.RawMessage) (string, error) {
	if list, rest, ok := weekPartArgs(args); ok {
		return weekPart(list, rest), nil
	}
	out, ok, err := weekList(args[:min(len(args), 6)])
	if err != nil || !ok {
		return "", err
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "", nil
	}
	return string(b), nil
}

// weekPartArgs recognises the part form: a list this func gave (a JSON
// object, which no list argument starts with) and the part to read. A list
// that is too large or does not decode gives an empty list, hence "".
func weekPartArgs(args []json.RawMessage) (weekOut, []json.RawMessage, bool) {
	if len(args) < 2 {
		return weekOut{}, nil, false
	}
	var s string
	if json.Unmarshal(args[0], &s) != nil || !strings.HasPrefix(s, `{"`) {
		return weekOut{}, nil, false
	}
	var out weekOut
	if len(s) > weekMaxBytes || json.Unmarshal([]byte(s), &out) != nil {
		return weekOut{}, args[1:], true
	}
	return out, args[1:], true
}

// weekList builds the list for the list arguments.
func weekList(args []json.RawMessage) (weekOut, bool, error) {
	at := now()
	a := parseWeekArgs(args)
	s := loadSettings()
	loc := s.location()
	from := civilOf(at, loc).at(0, 0, 0, loc)
	to := civilOf(at, loc).addDays(a.Days).at(0, 0, 0, loc)
	rows, err := queryRange(rangeQuery{From: from, To: to, Category: a.Category, Venue: a.Venue, StartsAfter: true, Limit: maxIndexRows})
	if errors.Is(err, errIndexNotReady) {
		return weekOut{}, false, nil
	}
	if err != nil {
		return weekOut{}, false, err
	}
	out, ok := buildWeek(rows, a, s, loc, at)
	return out, ok, nil
}

// weekPart reads one value of a list: rest is part, then the 0-based day, row
// and item numbers it needs. Counts come as that many "x" characters so that a
// template can loop with `range $i := len (...)`. A part or number that does
// not exist gives "".
//
//	days                     number of days
//	heading, more_url, more_label
//	rows day                 number of rows of the day
//	label day                the day's heading
//	badge day row item       one of the (at most weekBadges) badges, 0-based
//	extras day row           "x" when the row has any of the four below
//	time, title, url, venue, status, changed day row   ("changed" is "x" or "")
func weekPart(out weekOut, rest []json.RawMessage) string {
	var part string
	if json.Unmarshal(rest[0], &part) != nil {
		return ""
	}
	num := func(i int) int {
		var n int
		if i >= len(rest) || json.Unmarshal(rest[i], &n) != nil {
			return -1
		}
		return n
	}
	count := func(n int) string { return strings.Repeat("x", n) }
	switch part {
	case "days":
		return count(len(out.Days))
	case "heading":
		return out.Heading
	case "more_url", "more_label":
		if out.More == nil {
			return ""
		}
		if part == "more_url" {
			return out.More.URL
		}
		return out.More.Label
	}
	d := num(1)
	if d < 0 || d >= len(out.Days) {
		return ""
	}
	day := out.Days[d]
	switch part {
	case "label":
		return day.Label
	case "rows":
		return count(len(day.Rows))
	}
	r := num(2)
	if r < 0 || r >= len(day.Rows) {
		return ""
	}
	row := day.Rows[r]
	switch part {
	case "time":
		return row.Time
	case "title":
		return row.Title
	case "url":
		return row.URL
	case "venue":
		return row.Venue
	case "status":
		return row.Status
	case "changed":
		return count(map[bool]int{true: 1}[row.Changed])
	case "extras":
		// "x" when the row has a badge, venue, status or changed mark, so a
		// template makes those calls only for such rows (each call costs a
		// host round trip).
		return count(map[bool]int{true: 1}[len(row.Badges) > 0 || row.Venue != "" || row.Status != "" || row.Changed])
	case "badge":
		if i := num(3); i >= 0 && i < len(row.Badges) {
			return row.Badges[i]
		}
	}
	return ""
}

const (
	weekTitleRunes = 120
	weekBadgeRunes = 40
	weekVenueRunes = 80
	weekBadges     = 2
	weekMaxBytes   = 60 << 10 // the host cuts a func's output at 64 KiB
)

// clockText is the time of day: 24-hour without a leading zero ("9:00",
// "17:30") for the short and iso formats, "9:00 am" for us.
func clockText(t time.Time, format string) string {
	if format == "us" {
		return t.Format("3:04 pm")
	}
	return strconv.Itoa(t.Hour()) + ":" + t.Format("04")
}

// changedTime reports a date moved from the event's usual time (the rule the
// iCal UID follows). Rows from before the day column (OccDay "") never count.
func changedTime(e Event, loc *time.Location) bool {
	if e.OccDay == "" || e.BaseStart.IsZero() {
		return false
	}
	st := e.Start.In(loc)
	if st.Format("2006-01-02") != e.OccDay {
		return true
	}
	if e.AllDay {
		return false
	}
	b := e.BaseStart.In(loc)
	return st.Hour() != b.Hour() || st.Minute() != b.Minute()
}

// statusText is the visible mark of an event that is not going ahead as planned.
func statusText(status string) string {
	switch status {
	case "cancelled":
		return "Cancelled"
	case "postponed":
		return "Postponed"
	}
	return ""
}

// weekEntry is a listed date before grouping.
type weekEntry struct {
	key   string // local day, YYYY-MM-DD
	start time.Time
	loc   *time.Location
	row   weekRow
}

// buildWeek shapes index rows into days of rows; false when nothing is listed.
func buildWeek(rows []apiRow, a weekArgs, s settings, siteLoc *time.Location, at time.Time) (weekOut, bool) {
	var list []weekEntry
	for _, r := range rows {
		if !s.accepts(r.SchemaSlug) {
			continue
		}
		e := r.event(siteLoc)
		loc := dateLocation(e, siteLoc)
		if !e.AllDay && e.Start.Before(at) {
			continue
		}
		st := e.Start.In(loc)
		row := weekRow{
			Time: "All day", Title: capRunes(e.Name, weekTitleRunes), URL: e.URL,
			Venue:   capRunes(strings.TrimSpace(e.Venue), weekVenueRunes),
			Changed: changedTime(e, loc), Status: statusText(e.EventStatus),
		}
		if !e.AllDay {
			row.Time = clockText(st, s.DateFormat)
		}
		for _, tag := range e.Tags {
			if tag = strings.TrimSpace(tag); tag != "" && len(row.Badges) < weekBadges {
				row.Badges = append(row.Badges, capRunes(tag, weekBadgeRunes))
			}
		}
		list = append(list, weekEntry{key: st.Format("2006-01-02"), start: e.Start, loc: loc, row: row})
	}
	sort.SliceStable(list, func(i, j int) bool {
		x, y := list[i], list[j]
		if x.key != y.key {
			return x.key < y.key
		}
		if !x.start.Equal(y.start) {
			return x.start.Before(y.start)
		}
		return x.row.Title < y.row.Title
	})
	out := weekOut{Heading: a.Heading}
	if len(list) > weekMaxRows && !(a.Days == 28 && a.LinkURL == "") {
		next := list[weekMaxRows].key
		list = dropPartialDay(list[:weekMaxRows], next)
		if a.LinkURL != "" {
			out.More = &weekLink{URL: a.LinkURL, Label: a.LinkLabel}
		}
	}
	if len(rows) >= maxIndexRows && len(list) > 0 {
		// the query limit cut the list; its last day may be incomplete
		cut := dropPartialDay(list, "")
		if len(cut) < len(list) && a.LinkURL != "" {
			out.More = &weekLink{URL: a.LinkURL, Label: a.LinkLabel}
		}
		list = cut
	}
	// the venue shows only when the listed rows span more than one
	venues := map[string]bool{}
	for _, en := range list {
		if v := strings.ToLower(en.row.Venue); v != "" {
			venues[v] = true
		}
	}
	lastKey := ""
	for _, en := range list {
		if len(venues) < 2 {
			en.row.Venue = ""
		}
		if n := len(out.Days); n == 0 || en.key != lastKey {
			out.Days = append(out.Days, weekDay{Label: formatDate(en.start, at, s.DateFormat, en.loc)})
			lastKey = en.key
		}
		d := &out.Days[len(out.Days)-1]
		d.Rows = append(d.Rows, en.row)
	}
	// whole trailing days go until the output fits; a cut day is never printed
	for len(out.Days) > 1 {
		if b, err := json.Marshal(out); err != nil || len(b) <= weekMaxBytes {
			break
		}
		out.Days = out.Days[:len(out.Days)-1]
		if a.LinkURL != "" {
			out.More = &weekLink{URL: a.LinkURL, Label: a.LinkLabel}
		}
	}
	return out, len(out.Days) > 0
}
