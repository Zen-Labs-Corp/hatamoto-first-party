package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The three section types of the date pages, declared in the manifest under
// render_page.sections so they work on any page.
const (
	dateCheckSection = "quotes_date_check"
	calendarSection  = "quotes_calendar_month"
	priceGridSection = "quotes_price_grid"

	dateCheckBlockID = "quotes-date-check"
	calendarBlockID  = "quotes-calendar"
	maxCalendars     = 12
	maxUnits         = 10000
)

func isDateSection(typ string) bool {
	return typ == dateCheckSection || typ == calendarSection || typ == priceGridSection
}

// datesFilter fills the date sections on /dates and on any page that holds
// one. A page without them returns at once, before any host call; so does a
// site with dates off after reading the settings.
func datesFilter(p sdk.PageContext) sdk.PageContext {
	if p.Path != datesPath {
		has := false
		for _, b := range p.Blocks {
			has = has || isDateSection(b.Type)
		}
		if !has {
			return p
		}
	}
	q := cleanDatesQuery(p.Query)
	s, err := publicSettings()
	var rs []resource
	if err == nil {
		if !datesOn(s) {
			return p
		}
		rs, err = publicResources() // never refreshes: an anonymous hit must not reach the host; maintain and the admin do
	}
	content := func(typ, variant string) map[string]any {
		if err != nil {
			// No settings or resources and no memo copy: say so instead of
			// serving the page without its date sections.
			return map[string]any{"unavailable": true}
		}
		return datesContent(typ, s, rs, q, variant, publicZone())
	}
	blocks := append([]sdk.Block(nil), p.Blocks...)
	found := false
	for i, b := range blocks {
		if !isDateSection(b.Type) {
			continue
		}
		found = true
		variant, _ := b.Fields["variant"].(string)
		blocks[i] = sdk.Block{ID: b.ID, Type: b.Type, Title: b.Title, Content: content(b.Type, variant)}
	}
	p.Blocks = blocks
	if !found {
		// /dates with no section on it: the date check in the quotes slot and
		// the calendars under it.
		p = placeBlock(p, dateCheckSection, content(dateCheckSection, ""))
		p.Blocks = append(p.Blocks, sdk.Block{ID: calendarBlockID, Type: calendarSection, Content: content(calendarSection, "")})
	}
	return p
}

// datesQuery is the validated query of the date pages.
type datesQuery struct {
	Month, Date, Resource string
	Units                 int
}

func cleanDatesQuery(raw map[string]string) datesQuery {
	q := datesQuery{Resource: strings.TrimSpace(raw["resource"])}
	if len(q.Resource) > 200 {
		q.Resource = ""
	}
	if _, ok := parseMonth(raw["month"]); ok {
		q.Month = raw["month"]
	}
	if t, err := time.Parse(dateLayout, raw["date"]); err == nil && t.Format(dateLayout) == raw["date"] {
		q.Date = raw["date"]
	}
	if q.Month == "" && q.Date != "" {
		q.Month = q.Date[:7] // the calendars open on the checked day's month
	}
	if n, err := strconv.Atoi(raw["units"]); err == nil && n >= 1 && n <= maxUnits {
		q.Units = n
	}
	return q
}

// pickResources keeps the resources that name want (slug or name, any case);
// an empty want keeps them all.
func pickResources(rs []resource, want string) []resource {
	if want == "" {
		return rs
	}
	var out []resource
	for _, r := range rs {
		if strings.EqualFold(r.Slug, want) || strings.EqualFold(r.Name, want) {
			out = append(out, r)
		}
	}
	return out
}

// clampMonth is the month the calendar shows: the asked one inside the
// booking window, else the current month (calendarMonth applies the same rule).
func clampMonth(s settings, month, zone string) time.Time {
	today := siteDay(zone)
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	m, ok := parseMonth(month)
	if !ok || m.Before(first) || m.After(first.AddDate(0, s.Dates.WindowMonths, 0)) {
		return first
	}
	return m
}

// datesContent builds the content of one date section. A failure shows the
// section with an "unavailable" note; it never fails the page.
func datesContent(typ string, s settings, rs []resource, q datesQuery, variant, zone string) map[string]any {
	// The host hands sections plain JSON values, so every field is converted.
	return asMap(datesContentRaw(typ, s, rs, q, variant, zone))
}

func datesContentRaw(typ string, s settings, rs []resource, q datesQuery, variant, zone string) map[string]any {
	switch typ {
	case dateCheckSection:
		return dateCheckContent(s, rs, q, zone)
	case calendarSection:
		return calendarContent(s, pickResources(rs, firstNonEmpty(variant, q.Resource)), q, zone)
	}
	return priceGridContent(s, pickResources(rs, variant), zone)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// asMap turns a view model into the map a section reads.
func asMap(v any) map[string]any {
	raw, err := json.Marshal(v)
	if err != nil {
		return map[string]any{"unavailable": true}
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return map[string]any{"unavailable": true}
	}
	return m
}

// resourceLabel is the resource type as a field label: "meeting-room" becomes
// "Meeting room". It falls back to "Choice".
func resourceLabel(kind string) string {
	v := strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(kind))
	if v == "" {
		return "Choice"
	}
	return strings.ToUpper(v[:1]) + v[1:]
}

type resourceOption struct {
	Name     string `json:"name"`
	Selected bool   `json:"selected"`
}

func dateCheckContent(s settings, rs []resource, q datesQuery, zone string) map[string]any {
	c := map[string]any{"date": q.Date, "units_label": s.Dates.UnitsLabel, "action": datesPath}
	if q.Units > 0 {
		c["units"] = q.Units
	}
	opts := make([]resourceOption, 0, len(rs))
	for _, r := range rs {
		opts = append(opts, resourceOption{Name: r.Name, Selected: strings.EqualFold(r.Name, q.Resource) || strings.EqualFold(r.Slug, q.Resource)})
	}
	c["options"] = opts
	c["resource_label"] = resourceLabel(s.Dates.ResourceType)
	if q.Date == "" {
		return c
	}
	today := siteDay(zone)
	day, _ := time.Parse(dateLayout, q.Date)
	if day.Before(today) || day.After(today.AddDate(0, s.Dates.WindowMonths, 0)) {
		c["error"] = "That date is outside the dates we take bookings for."
		return c
	}
	// The whole month of the day: one read serves every day checked in it.
	first := q.Date[:7] + "-01"
	last := day.AddDate(0, 1, -day.Day()).Format(dateLayout)
	rows, b, err := publicRange(s, first, last)
	if err != nil {
		c["unavailable"] = true
		return c
	}
	c["day_label"] = day.Format("Monday 2 January 2006")
	c["searched"] = true
	c["rows"] = dateCheck(s, pickResources(rs, q.Resource), b, rows, q.Date, q.Units)
	return c
}

func calendarContent(s settings, rs []resource, q datesQuery, zone string) map[string]any {
	if len(rs) > maxCalendars {
		rs = rs[:maxCalendars]
	}
	m := clampMonth(s, q.Month, zone)
	first := m.Format(dateLayout)
	last := m.AddDate(0, 1, -1).Format(dateLayout)
	rows, b, err := publicRange(s, first, last)
	if err != nil {
		return map[string]any{"unavailable": true}
	}
	cals := make([]calMonth, 0, len(rs))
	for _, r := range rs {
		cm := calendarMonth(s, r, b, rows, m.Format(monthLayout), zone, q.Units)
		cals = append(cals, cm)
	}
	linkCalendars(cals)
	return map[string]any{"calendars": cals}
}

// linkCalendars gives each calendar a link that skips to the next one, the
// last a link past them all. A single calendar needs none.
func linkCalendars(cals []calMonth) {
	if len(cals) < 2 {
		return
	}
	for i := range cals {
		if i < len(cals)-1 {
			cals[i].SkipHref, cals[i].SkipLabel = "#"+cals[i+1].ID, "Skip to "+cals[i+1].Name
		} else {
			cals[i].SkipHref, cals[i].SkipLabel = "#hm-quotes-cal-end", "Skip past the calendars"
		}
	}
}

func priceGridContent(s settings, rs []resource, zone string) map[string]any {
	today := siteDay(zone)
	_, b, err := publicRange(s, today.Format(dateLayout), today.AddDate(0, 12, -1).Format(dateLayout))
	if err != nil {
		return map[string]any{"unavailable": true}
	}
	return asMap(buildPriceGrid(s, rs, b, today.Year()))
}
