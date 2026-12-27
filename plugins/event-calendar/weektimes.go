package main

import (
	"encoding/json"
	"errors"
	"math"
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
	var s string
	if json.Unmarshal(args[i], &s) != nil {
		return def
	}
	return strings.TrimSpace(s)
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

// weekLinkURL keeps a relative path ("/x", not "//x") or an http(s) URL.
func weekLinkURL(u string) string {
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
// link_url link_label`: the occurrences of the next 7, 14 or 28 days of one
// category as JSON for the week_times templates (decoded with fromJSON). It
// reads the index once. Bad input falls back to the defaults and no rows give
// an empty string; only a database failure is an error, so that the host does
// not cache the page.
func weekTimesFunc(args []json.RawMessage) (string, error) {
	a := parseWeekArgs(args)
	s := loadSettings()
	loc := s.location()
	at := now()
	from := civilOf(at, loc).at(0, 0, 0, loc)
	to := civilOf(at, loc).addDays(a.Days).at(0, 0, 0, loc)
	rows, err := queryRange(rangeQuery{From: from, To: to, Category: a.Category, Venue: a.Venue, StartsAfter: true, Limit: maxIndexRows})
	if errors.Is(err, errIndexNotReady) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	out, ok := buildWeek(rows, a, s, loc, at)
	if !ok {
		return "", nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "", nil
	}
	return string(b), nil
}

// buildWeek shapes index rows into days of rows; false when nothing is listed.
func buildWeek(rows []apiRow, a weekArgs, s settings, siteLoc *time.Location, at time.Time) (weekOut, bool) {
	out := weekOut{Heading: a.Heading}
	var day *weekDay
	lastKey := ""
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
		if key := st.Format("2006-01-02"); day == nil || key != lastKey {
			out.Days = append(out.Days, weekDay{Label: formatDate(e.Start, at, s.DateFormat, loc)})
			day, lastKey = &out.Days[len(out.Days)-1], key
		}
		clock := "All day"
		if !e.AllDay {
			clock = st.Format("15:04")
		}
		day.Rows = append(day.Rows, weekRow{Time: clock, Title: e.Name, URL: e.URL})
	}
	return out, len(out.Days) > 0
}
