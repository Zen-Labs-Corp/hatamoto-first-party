package main

import (
	"slices"
	"strings"
	"time"
)

// availabilities are the values of the ticket_availability field.
var availabilities = []string{"on_sale", "few_left", "sold_out", "not_yet", "free"}

const (
	maxLineup     = 20
	maxLineupName = 200
)

// availabilityOf returns v when it is a known ticket availability, else "".
func availabilityOf(v string) string {
	if slices.Contains(availabilities, v) {
		return v
	}
	return ""
}

// lineupOf reads the lineup attribute: at most maxLineup names, each at most
// maxLineupName bytes, empty entries dropped.
func lineupOf(attrs map[string]any) []string {
	names := attrStrings(attrs, "lineup")
	if len(names) > maxLineup {
		names = names[:maxLineup]
	}
	for i, n := range names {
		names[i] = capBytes(n, maxLineupName)
	}
	return names
}

// effectiveAvailability is the availability at the moment at: "not yet on
// sale" turns into "on sale" once its on-sale time has passed.
func effectiveAvailability(e Event, at time.Time) string {
	if e.TicketAvailability == "not_yet" && !e.OnSaleAt.IsZero() && !at.Before(e.OnSaleAt) {
		return "on_sale"
	}
	return e.TicketAvailability
}

// availabilityLabel is the text of the ticket chip; "" without availability.
func availabilityLabel(e Event, s settings, loc *time.Location, at time.Time) string {
	switch effectiveAvailability(e, at) {
	case "on_sale":
		return "On sale"
	case "few_left":
		return "Few left"
	case "sold_out":
		return "Sold out"
	case "free":
		return "Free"
	case "not_yet":
		if e.OnSaleAt.IsZero() {
			return "Not on sale yet"
		}
		return "On sale " + formatWhen(e.OnSaleAt, time.Time{}, false, false, s.DateFormat, loc, at)
	}
	return ""
}

// previousWhen is the day a rescheduled event was planned before; "" for any
// other event.
func previousWhen(e Event, s settings, loc *time.Location, at time.Time) string {
	if e.EventStatus != "rescheduled" || e.PreviousStart.IsZero() {
		return ""
	}
	return formatDate(e.PreviousStart, at, s.DateFormat, loc)
}

// lineupText joins the lineup for display.
func lineupText(e Event) string {
	return strings.Join(e.Lineup, " · ")
}
