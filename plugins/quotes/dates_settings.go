package main

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

// dayGroup is a named set of weekdays that share a price. Key is the stored
// form (days joined by "-", in week order), used in date_prices.day_group.
type dayGroup struct {
	Label string   `json:"label"`
	Days  []string `json:"days"`
	Key   string   `json:"key"`
}

// datesSettings configures dated resources. Everything is off while
// ResourceType is empty.
type datesSettings struct {
	ResourceType     string
	CapacityField    string
	ExclusiveField   string
	Covers           map[string][]string
	DayGroups        []dayGroup
	HoldDays         int
	HoldReminderDays int
	HoldExpiry       string // release | warn
	Queue            bool
	ShowHeld         string // held | free
	ShowPrices       bool
	HoldOnSend       bool
	WindowMonths     int
	EnquirePath      string
	UnitsLabel       string
	TourPage         string
}

// datesOn reports whether dated resources are in use.
func datesOn(s settings) bool { return s.Dates.ResourceType != "" }

// rawDates is the part of the saved settings that dated resources read.
type rawDates struct {
	ResourceType   string          `json:"resource_type"`
	CapacityField  *string         `json:"resource_capacity_field"`
	ExclusiveField *string         `json:"resource_exclusive_field"`
	Covers         json.RawMessage `json:"covers"`
	DayGroups      json.RawMessage `json:"day_groups"`
	HoldDays       *int            `json:"hold_days"`
	ReminderDays   *int            `json:"hold_reminder_days"`
	HoldExpiry     string          `json:"hold_expiry"`
	Queue          *bool           `json:"queue"`
	ShowHeld       string          `json:"show_held"`
	ShowPrices     *bool           `json:"show_prices"`
	HoldOnSend     *bool           `json:"hold_on_send"`
	WindowMonths   *int            `json:"date_window_months"`
	EnquirePath    *string         `json:"enquire_path"`
	UnitsLabel     *string         `json:"units_label"`
	TourPage       string          `json:"tour_page"`
}

var (
	resourceTypeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	resourceSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,199}$`)
	fieldNameRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// weekDays is the week in order; the keys of day groups use this order.
var weekDays = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

const (
	defaultCapacityField  = "seated"
	defaultExclusiveField = "exclusive"
	defaultEnquirePath    = "/enquire"
	defaultUnitsLabel     = "People"
)

// defaultDayGroups equals the manifest default of day_groups.
func defaultDayGroups() []dayGroup {
	return cleanDayGroups([]dayGroup{
		{Label: "Mon to Wed", Days: []string{"mon", "tue", "wed"}},
		{Label: "Thu and Sun", Days: []string{"thu", "sun"}},
		{Label: "Friday", Days: []string{"fri"}},
		{Label: "Saturday", Days: []string{"sat"}},
	})
}

// cleanDates validates the raw values; anything invalid falls back to its default.
func cleanDates(raw rawDates) datesSettings {
	d := datesSettings{
		CapacityField:    defaultCapacityField,
		ExclusiveField:   defaultExclusiveField,
		Covers:           map[string][]string{},
		HoldDays:         7,
		HoldReminderDays: 2,
		HoldExpiry:       "release",
		Queue:            true,
		ShowHeld:         "held",
		ShowPrices:       true,
		HoldOnSend:       true,
		WindowMonths:     36,
		EnquirePath:      defaultEnquirePath,
		UnitsLabel:       defaultUnitsLabel,
	}
	if resourceTypeRe.MatchString(raw.ResourceType) {
		d.ResourceType = raw.ResourceType
	}
	if raw.CapacityField != nil && fieldNameRe.MatchString(*raw.CapacityField) {
		d.CapacityField = *raw.CapacityField
	}
	if raw.ExclusiveField != nil && fieldNameRe.MatchString(*raw.ExclusiveField) {
		d.ExclusiveField = *raw.ExclusiveField
	}
	d.Covers = cleanCovers(raw.Covers)
	d.DayGroups = defaultDayGroups()
	if groups := decodeDayGroups(raw.DayGroups); len(groups) > 0 {
		d.DayGroups = groups
	}
	if raw.HoldDays != nil && *raw.HoldDays >= 1 && *raw.HoldDays <= 90 {
		d.HoldDays = *raw.HoldDays
	}
	if d.HoldReminderDays >= d.HoldDays {
		d.HoldReminderDays = d.HoldDays - 1
	}
	if raw.ReminderDays != nil && *raw.ReminderDays >= 0 && *raw.ReminderDays <= 30 && *raw.ReminderDays < d.HoldDays {
		d.HoldReminderDays = *raw.ReminderDays
	}
	if raw.HoldExpiry == "release" || raw.HoldExpiry == "warn" {
		d.HoldExpiry = raw.HoldExpiry
	}
	if raw.Queue != nil {
		d.Queue = *raw.Queue
	}
	if raw.ShowHeld == "held" || raw.ShowHeld == "free" {
		d.ShowHeld = raw.ShowHeld
	}
	if raw.ShowPrices != nil {
		d.ShowPrices = *raw.ShowPrices
	}
	if raw.HoldOnSend != nil {
		d.HoldOnSend = *raw.HoldOnSend
	}
	if raw.WindowMonths != nil && *raw.WindowMonths >= 1 && *raw.WindowMonths <= 60 {
		d.WindowMonths = *raw.WindowMonths
	}
	if raw.EnquirePath != nil && sameSitePath(*raw.EnquirePath) {
		d.EnquirePath = strings.TrimSpace(*raw.EnquirePath)
	}
	if raw.UnitsLabel != nil {
		if l := capRunes(strings.TrimSpace(*raw.UnitsLabel), 40); l != "" {
			d.UnitsLabel = l
		}
	}
	if sameSitePath(raw.TourPage) {
		d.TourPage = strings.TrimSpace(raw.TourPage)
	}
	return d
}

// cleanCovers reads the covers object map: resource slug to the slugs it
// covers. Bad slugs are dropped, a resource never covers itself.
func cleanCovers(raw json.RawMessage) map[string][]string {
	out := map[string][]string{}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return out
	}
	var in map[string][]string
	if json.Unmarshal(raw, &in) != nil {
		return out
	}
	for slug, list := range in {
		if !resourceSlugRe.MatchString(slug) {
			continue
		}
		seen := map[string]bool{slug: true}
		kept := []string{}
		for _, c := range list {
			if resourceSlugRe.MatchString(c) && !seen[c] && len(kept) < 64 {
				seen[c] = true
				kept = append(kept, c)
			}
		}
		out[slug] = kept
	}
	return out
}

func decodeDayGroups(raw json.RawMessage) []dayGroup {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	var in []dayGroup
	if json.Unmarshal(raw, &in) != nil {
		return nil
	}
	return cleanDayGroups(in)
}

// cleanDayGroups keeps groups with a label and at least one new weekday. A day
// that is already in an earlier group is dropped from later ones.
func cleanDayGroups(in []dayGroup) []dayGroup {
	taken := map[string]bool{}
	out := []dayGroup{}
	for _, g := range in {
		label := capRunes(strings.TrimSpace(g.Label), 40)
		has := map[string]bool{}
		for _, d := range g.Days {
			has[strings.ToLower(strings.TrimSpace(d))] = true
		}
		var days []string
		for _, d := range weekDays {
			if has[d] && !taken[d] {
				taken[d] = true
				days = append(days, d)
			}
		}
		if label == "" || len(days) == 0 {
			continue
		}
		out = append(out, dayGroup{Label: label, Days: days, Key: strings.Join(days, "-")})
	}
	return out
}
