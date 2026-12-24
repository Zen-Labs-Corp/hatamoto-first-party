package main

import (
	"encoding/json"
	"time"

	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFunc("ticketlabel", ticketlabelFunc)
	guest.OnFunc("ticketstate", ticketstateFunc)
	guest.OnFunc("previouswhen", previouswhenFunc)
}

// ticketArgs builds the part of an event the ticket funcs read. Arguments
// are the stored attribute values, so a bad value reads as unset.
func ticketArgs(availability, onSaleAt string, loc *time.Location) Event {
	e := Event{TicketAvailability: availabilityOf(availability)}
	if t, ok := parseTime(onSaleAt, loc); ok {
		e.OnSaleAt = t
	}
	return e
}

func argAt(args []json.RawMessage, i int) string {
	if i < len(args) {
		return jsonString(args[i])
	}
	return ""
}

// ticketlabelFunc is the template func `ticketlabel availability on_sale_at
// time_zone`: the text of the card's ticket chip, so the partial and the card
// agree. Bad input renders nothing, never an error.
func ticketlabelFunc(args []json.RawMessage) (string, error) {
	s := loadSettings()
	loc := zoneOr(argAt(args, 2), s.location())
	return availabilityLabel(ticketArgs(argAt(args, 0), argAt(args, 1), loc), s, loc, now()), nil
}

// ticketstateFunc is the template func `ticketstate availability on_sale_at`:
// the availability in force now (a lapsed not_yet reads on_sale), for the chip
// class.
func ticketstateFunc(args []json.RawMessage) (string, error) {
	s := loadSettings()
	return effectiveAvailability(ticketArgs(argAt(args, 0), argAt(args, 1), s.location()), now()), nil
}

// previouswhenFunc is the template func `previouswhen event_status
// previous_start_at time_zone`: the day a rescheduled event was planned
// before, empty for any other event.
func previouswhenFunc(args []json.RawMessage) (string, error) {
	s := loadSettings()
	loc := zoneOr(argAt(args, 2), s.location())
	e := Event{EventStatus: argAt(args, 0)}
	if t, ok := parseTime(argAt(args, 1), loc); ok {
		e.PreviousStart = t
	}
	return previousWhen(e, s, loc, now()), nil
}
