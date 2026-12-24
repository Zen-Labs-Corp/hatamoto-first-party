package main

import (
	"strings"
	"testing"
	"time"
)

func TestAvailabilityOf(t *testing.T) {
	for _, v := range availabilities {
		if availabilityOf(v) != v {
			t.Errorf("availabilityOf(%q) dropped a known value", v)
		}
	}
	for _, v := range []string{"", "cancelled", "On sale", "sold-out"} {
		if got := availabilityOf(v); got != "" {
			t.Errorf("availabilityOf(%q) = %q, want empty", v, got)
		}
	}
}

func TestAvailabilityLabels(t *testing.T) {
	loc := time.UTC
	at := time.Date(2027, 1, 10, 12, 0, 0, 0, loc)
	future := time.Date(2027, 1, 15, 10, 0, 0, 0, loc) // a Friday
	past := time.Date(2027, 1, 5, 10, 0, 0, 0, loc)
	tests := []struct {
		name      string
		ev        Event
		label     string
		effective string
	}{
		{"none", Event{}, "", ""},
		{"on sale", Event{TicketAvailability: "on_sale"}, "On sale", "on_sale"},
		{"few left", Event{TicketAvailability: "few_left"}, "Few left", "few_left"},
		{"sold out", Event{TicketAvailability: "sold_out"}, "Sold out", "sold_out"},
		{"free", Event{TicketAvailability: "free"}, "Free", "free"},
		{"not yet without time", Event{TicketAvailability: "not_yet"}, "Not on sale yet", "not_yet"},
		{"not yet before the time", Event{TicketAvailability: "not_yet", OnSaleAt: future}, "On sale Fri 15 Jan, 10:00 am", "not_yet"},
		{"not yet after the time", Event{TicketAvailability: "not_yet", OnSaleAt: past}, "On sale", "on_sale"},
		{"not yet at the time", Event{TicketAvailability: "not_yet", OnSaleAt: at}, "On sale", "on_sale"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := availabilityLabel(tc.ev, defaultSettings(), loc, at); got != tc.label {
				t.Errorf("label = %q, want %q", got, tc.label)
			}
			if got := effectiveAvailability(tc.ev, at); got != tc.effective {
				t.Errorf("effective = %q, want %q", got, tc.effective)
			}
		})
	}
}

func TestPreviousWhen(t *testing.T) {
	loc := time.UTC
	at := time.Date(2027, 1, 10, 12, 0, 0, 0, loc)
	prev := time.Date(2027, 3, 2, 19, 0, 0, 0, loc)
	s := defaultSettings()
	if got := previousWhen(Event{EventStatus: "rescheduled", PreviousStart: prev}, s, loc, at); got != "Tue 2 Mar" {
		t.Errorf("rescheduled = %q", got)
	}
	if got := previousWhen(Event{EventStatus: "rescheduled"}, s, loc, at); got != "" {
		t.Errorf("rescheduled without a previous start = %q", got)
	}
	if got := previousWhen(Event{EventStatus: "postponed", PreviousStart: prev}, s, loc, at); got != "" {
		t.Errorf("postponed = %q", got)
	}
}

func TestLineupOf(t *testing.T) {
	attrs := map[string]any{"lineup": []any{" First ", "", "  ", "Second", 7}}
	if got := lineupText(Event{Lineup: lineupOf(attrs)}); got != "First · Second" {
		t.Errorf("lineup text = %q", got)
	}
	var many []any
	for i := 0; i < maxLineup+5; i++ {
		many = append(many, "Act")
	}
	if got := lineupOf(map[string]any{"lineup": many}); len(got) != maxLineup {
		t.Errorf("lineup length = %d, want %d", len(got), maxLineup)
	}
	long := strings.Repeat("é", maxLineupName)
	if got := lineupOf(map[string]any{"lineup": []any{long}}); len(got) != 1 || len(got[0]) > maxLineupName || strings.ContainsRune(got[0], 0xFFFD) {
		t.Errorf("long name = %d bytes", len(got[0]))
	}
	if lineupText(Event{}) != "" {
		t.Error("empty lineup should give no text")
	}
}

func TestEventReadsTheNewFields(t *testing.T) {
	raw := entityDTO{ID: "x", Slug: "x", Name: "X", Status: "published", SchemaSlug: "calendar-event", Attributes: []byte(`{"start_at":"2027-02-14T19:00:00Z",
	 "event_status":"rescheduled","previous_start_at":"2027-02-07T19:00:00Z","ticket_availability":"not_yet","on_sale_at":"2027-01-20T10:00:00Z","lineup":["A","B"]}`)}
	e, ok := eventFromEntity(raw, defaultSettings())
	if !ok || e.EventStatus != "rescheduled" || e.TicketAvailability != "not_yet" || e.OnSaleAt.IsZero() || e.PreviousStart.IsZero() || len(e.Lineup) != 2 {
		t.Errorf("event = %+v", e)
	}
	raw.Attributes = []byte(`{"start_at":"2027-02-14T19:00:00Z","ticket_availability":"maybe"}`)
	if e, _ := eventFromEntity(raw, defaultSettings()); e.TicketAvailability != "" {
		t.Errorf("unknown availability = %q, want empty", e.TicketAvailability)
	}
}
