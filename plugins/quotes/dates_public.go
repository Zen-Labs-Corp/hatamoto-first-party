package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The public view models of the date pages. They are built from dates rows
// that carry no request or customer data (publicDatesSQL selects none), and
// their types have no field that could hold it.

// datesPath is the public page of the date check and the calendar.
const datesPath = "/dates"

// dateRow is one dates row as the public pages see it.
type dateRow struct {
	Resource    string `json:"resource"`
	Date        string `json:"date"`
	State       string `json:"state"`
	ParentState string `json:"parent_state"`
}

const publicDatesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('resource', d.resource, 'date', d.date, 'state', d.state, 'parent_state', p.state)), '[]'::jsonb)
FROM dates d LEFT JOIN dates p ON p.id = d.parent_id WHERE d.date BETWEEN $1::date AND $2::date`

// loadPublicDates reads the dates rows of the days from..to (YYYY-MM-DD).
func loadPublicDates(from, to string) ([]dateRow, error) {
	var rows []dateRow
	if err := dbJSON(publicDatesSQL, &rows, from, to); err != nil {
		return nil, err
	}
	return rows, nil
}

// dateIndex finds a row by resource and day.
type dateIndex map[string]dateRow

func indexDates(rows []dateRow) dateIndex {
	idx := dateIndex{}
	for _, r := range rows {
		idx[r.Resource+"|"+r.Date] = r
	}
	return idx
}

// publicState is what a visitor sees for a row: free, held, booked or closed.
// A held row shows as free when show_held is free; a covered row shows the
// state of the row that covers it.
func publicState(rowState, parentState, showHeld string) string {
	switch rowState {
	case "held":
		if showHeld == "free" {
			return "free"
		}
		return "held"
	case "booked":
		return "booked"
	case "closed":
		return "closed"
	case "covered":
		return publicState(parentState, "", showHeld)
	}
	return "free"
}

// dayState is the public state of r on day, with its price. An exclusive
// resource is taken when a resource it covers is: closed or booked beats held
// (the hold guard refuses on any row of a covered space).
func dayState(s settings, idx dateIndex, b priceBook, r resource, day string) (state string, p dayPrice) {
	p = priceFor(b, r.Slug, day)
	if p.Closed {
		return "closed", p
	}
	state = "free"
	if row, ok := idx[r.Slug+"|"+day]; ok {
		state = publicState(row.State, row.ParentState, s.Dates.ShowHeld)
	}
	if state == "free" || state == "held" {
		for _, slug := range r.Covers {
			row, ok := idx[slug+"|"+day]
			if !ok {
				continue
			}
			switch publicState(row.State, row.ParentState, s.Dates.ShowHeld) {
			case "booked":
				return "booked", p
			case "closed":
				return "closed", p
			case "held":
				state = "held"
			}
		}
	}
	return state, p
}

// priceText is the price of a free day, "" when prices are hidden or unset.
func priceText(s settings, state string, p dayPrice) string {
	if !s.Dates.ShowPrices || state != "free" || !p.Has {
		return ""
	}
	return clientMoney(p.Amount, s.Currency)
}

// enquireURL links to the enquiry page with the date, the resource name and
// the number of units filled in.
func enquireURL(s settings, day, name string, units int) string {
	q := url.Values{"date": {day}, "resource": {name}}
	if units > 0 {
		q.Set("units", strconv.Itoa(units))
	}
	return s.Dates.EnquirePath + "?" + q.Encode()
}

// checkRow is one resource in the answer of the date check.
type checkRow struct {
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	State      string `json:"state"`
	Price      string `json:"price"`
	Note       string `json:"note"`
	Fits       bool   `json:"fits"`
	EnquireURL string `json:"enquire_url"`
}

// dateCheck answers, for one day and a number of units, which resources fit
// and what state each is in. units 0 means any size.
func dateCheck(s settings, rs []resource, b priceBook, rows []dateRow, day string, units int) []checkRow {
	idx := indexDates(rows)
	label := strings.ToLower(s.Dates.UnitsLabel)
	out := make([]checkRow, 0, len(rs))
	for _, r := range rs {
		state, p := dayState(s, idx, b, r, day)
		fits := units == 0 || r.Capacity >= units
		unknown := units > 0 && r.Capacity == 0
		row := checkRow{Name: r.Name, Slug: r.Slug, State: state, Price: priceText(s, state, p), Fits: fits}
		capacity := strconv.Itoa(r.Capacity) + " " + label
		switch {
		case unknown:
			row.Note = "No capacity is listed for " + r.Name + ". Ask us whether it suits " + strconv.Itoa(units) + " " + label + "."
		case r.Capacity > 0 && !fits:
			row.Note = "Up to " + capacity + ". Too small for " + strconv.Itoa(units) + "."
		case r.Capacity > 0:
			row.Note = "Up to " + capacity + "."
		}
		if (fits || unknown) && (state == "free" || state == "held") {
			row.EnquireURL = enquireURL(s, day, r.Name, units)
		}
		out = append(out, row)
	}
	return out
}

// calCell is one day of a month calendar. Day 0 is padding.
type calCell struct {
	Day   int    `json:"day"`
	Date  string `json:"date"`
	State string `json:"state"`
	Price string `json:"price"`
	Link  string `json:"link"`
	Label string `json:"label"`
}

// calMonth is one month of one resource. Prev and Next are empty at the ends
// of the booking window.
type calMonth struct {
	Resource string      `json:"resource"`
	Name     string      `json:"name"`
	Title    string      `json:"title"`
	Month    string      `json:"month"`
	Prev     string      `json:"prev"`
	Next     string      `json:"next"`
	Weeks    [][]calCell `json:"weeks"`

	ID        string `json:"id"`
	PrevLabel string `json:"prev_label"`
	NextLabel string `json:"next_label"`
	SkipHref  string `json:"skip_href"`
	SkipLabel string `json:"skip_label"`
}

// calendarAnchor is the id of the heading of the calendar of a resource.
func calendarAnchor(slug string) string {
	return "hm-quotes-cal-" + strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return '-'
	}, slug)
}

// stateWord is the state of a day as a screen reader says it.
func stateWord(state string) string {
	switch state {
	case "free":
		return "free"
	case "held":
		return "held"
	case "booked":
		return "booked"
	case "past":
		return "past"
	}
	return "closed"
}

const monthLayout = "2006-01"

// siteDay is today at the site, as a date at midnight UTC.
func siteDay(zone string) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	t := now().In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// parseMonth reads YYYY-MM; ok is false for anything else.
func parseMonth(v string) (time.Time, bool) {
	t, err := time.Parse(monthLayout, v)
	return t, err == nil && t.Format(monthLayout) == v
}

// calendarMonth builds the month calendar of r. A month outside the booking
// window falls back to the current month. Days before today and after the
// window show as closed; days before today are past. units is carried to the
// enquiry links.
func calendarMonth(s settings, r resource, b priceBook, rows []dateRow, month string, zone string, units int) calMonth {
	today := siteDay(zone)
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, s.Dates.WindowMonths, 0)
	m, ok := parseMonth(month)
	if !ok || m.Before(first) || m.After(last) {
		m = first
	}
	cm := calMonth{
		Resource: r.Slug, Name: r.Name, Title: m.Format("January 2006"), Month: m.Format(monthLayout),
		ID: calendarAnchor(r.Slug), PrevLabel: "Earlier month, " + r.Name, NextLabel: "Later month, " + r.Name,
	}
	link := func(t time.Time) string {
		return datesPath + "?" + url.Values{"month": {t.Format(monthLayout)}, "resource": {r.Slug}}.Encode()
	}
	if m.After(first) {
		cm.Prev = link(m.AddDate(0, -1, 0))
	}
	if m.Before(last) {
		cm.Next = link(m.AddDate(0, 1, 0))
	}
	idx := indexDates(rows)
	windowEnd := today.AddDate(0, s.Dates.WindowMonths, 0)
	lead := (int(m.Weekday()) + 6) % 7 // Monday first
	week := make([]calCell, 0, 7)
	for i := 0; i < lead; i++ {
		week = append(week, calCell{})
	}
	for d := m; d.Month() == m.Month(); d = d.AddDate(0, 0, 1) {
		day := d.Format(dateLayout)
		cell := calCell{Day: d.Day(), Date: day}
		if d.Before(today) {
			cell.State = "past"
		} else if d.After(windowEnd) {
			cell.State = "closed"
		} else {
			state, p := dayState(s, idx, b, r, day)
			cell.State, cell.Price = state, priceText(s, state, p)
			if state == "free" || state == "held" {
				cell.Link = enquireURL(s, day, r.Name, units)
			}
		}
		cell.Label = d.Format("Monday 2 January 2006") + ", " + r.Name + ", " + stateWord(cell.State)
		if cell.Price != "" {
			cell.Label += ", " + cell.Price
		}
		week = append(week, cell)
		if len(week) == 7 {
			cm.Weeks = append(cm.Weeks, week)
			week = make([]calCell, 0, 7)
		}
	}
	if len(week) > 0 {
		for len(week) < 7 {
			week = append(week, calCell{})
		}
		cm.Weeks = append(cm.Weeks, week)
	}
	return cm
}

// priceGrid is the seasons-by-day-groups table of each resource, and the
// special dates of the year. Hidden is true when show_prices is off.
type priceGrid struct {
	Year      int                `json:"year"`
	Hidden    bool               `json:"hidden"`
	Empty     bool               `json:"empty"` // nothing is priced: the page says so
	Groups    []string           `json:"groups"`
	Resources []priceGridRes     `json:"resources"`
	Specials  []priceGridSpecial `json:"specials"`
}

type priceGridRes struct {
	Name    string            `json:"name"`
	Seasons []priceGridSeason `json:"seasons"`
}

type priceGridSeason struct {
	Name   string   `json:"name"`
	From   string   `json:"from"`
	To     string   `json:"to"`
	Prices []string `json:"prices"` // one per group, "" when none
}

type priceGridSpecial struct {
	Date     string `json:"date"`
	Resource string `json:"resource"`
	Label    string `json:"label"`
	Text     string `json:"text"`
}

// buildPriceGrid builds the grid of the given resources from the book (loaded
// for the days the grid covers; year is the current one). Every price is read from the same table
// priceFor reads.
func buildPriceGrid(s settings, rs []resource, b priceBook, year int) priceGrid {
	g := priceGrid{Year: year, Groups: []string{}, Resources: []priceGridRes{}, Specials: []priceGridSpecial{}}
	if !s.Dates.ShowPrices {
		g.Hidden = true
		return g
	}
	for _, grp := range b.Groups {
		g.Groups = append(g.Groups, grp.Label)
	}
	names := map[string]string{}
	for _, r := range rs {
		names[r.Slug] = r.Name
		res := priceGridRes{Name: r.Name, Seasons: []priceGridSeason{}}
		for _, sn := range b.Seasons {
			ps := priceGridSeason{Name: sn.Name, From: sn.Start, To: sn.End}
			any := false
			for _, grp := range b.Groups {
				text := ""
				if a, ok := b.Prices[r.Slug][sn.ID][grp.Key]; ok {
					text, any = clientMoney(a, s.Currency), true
				}
				ps.Prices = append(ps.Prices, text)
			}
			if any {
				res.Seasons = append(res.Seasons, ps)
			}
		}
		g.Resources = append(g.Resources, res)
	}
	labels := map[string]string{}
	for _, grp := range b.Groups {
		labels[grp.Key] = grp.Label
	}
	for _, sp := range b.Specials {
		who := "All"
		if sp.Resource != "" {
			name, ok := names[sp.Resource]
			if !ok {
				continue
			}
			who = name
		}
		text := "Closed"
		switch {
		case sp.Amount != nil:
			text = clientMoney(*sp.Amount, s.Currency)
		case sp.DayGroup != "":
			text = "Priced as " + labels[sp.DayGroup]
		}
		g.Specials = append(g.Specials, priceGridSpecial{Date: sp.Date, Resource: who, Label: sp.Label, Text: text})
	}
	g.Empty = len(g.Specials) == 0
	for _, r := range g.Resources {
		if len(r.Seasons) > 0 {
			g.Empty = false
		}
	}
	return g
}
