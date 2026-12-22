package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readFileT(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSlotsMigrationShape(t *testing.T) {
	sql := readFileT(t, "migrations/007_slots.sql")
	for _, want := range []string{
		"UNIQUE (entity_id, starts_at)",
		"seats_each int NOT NULL DEFAULT 1 CHECK (seats_each BETWEEN 1 AND 100)",
		"status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'cancelled'))",
		"'booking_cancelled', 'booking_moved'",
		"'slot_cancelled', 'min_guests'",
		"ON orders (slot_id)",
		"ON attendees (slot_id",
		"ON slots (schedule_id)",
		"ON slot_types (type_id)",
		"slot_id bigint REFERENCES slots (id)",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("007_slots.sql lacks %q", want)
		}
	}
	for _, re := range []string{`weekdays\s+smallint\[\]`, `closed_dates\s+date\[\]`} {
		if !regexp.MustCompile(re).MatchString(sql) {
			t.Errorf("007_slots.sql does not match %s", re)
		}
	}
	if regexp.MustCompile(`slot_id\s+bigint[^,\n]*DEFAULT`).MatchString(sql) {
		t.Error("slot_id has a default")
	}
	if regexp.MustCompile(`(?i)tour|guide|departure`).MatchString(sql) {
		t.Error("007_slots.sql uses a kit-specific word")
	}
}

func TestSlotsMigrationNamesInContract(t *testing.T) {
	contract := readFileT(t, "CONTRACT-slots.md")
	for _, name := range []string{
		"schedules", "slots", "slot_types",
		"schedules.entity_id", "schedules.starts_on", "schedules.ends_on", "schedules.weekdays", "schedules.times",
		"schedules.duration_minutes", "schedules.capacity", "schedules.closed_dates", "schedules.time_zone",
		"schedules.notice_hours", "schedules.min_party", "schedules.max_party", "schedules.min_guests",
		"schedules.decide_hours", "schedules.filled_until",
		"slots.entity_id", "slots.schedule_id", "slots.starts_at", "slots.ends_at", "slots.capacity", "slots.taken",
		"slots.status", "slots.cancel_reason", "slots.alerted_at",
		"slot_types.slot_id", "slot_types.type_id",
		"ticket_types.seats_each", "ticket_types.whole_slot",
		"orders.slot_id", "orders.manage_hash", "attendees.slot_id", "attendees.places",
		"slot_cancelled", "min_guests", "booking_cancelled", "booking_moved",
	} {
		if !strings.Contains(contract, "`"+name+"`") {
			t.Errorf("CONTRACT-slots.md does not name `%s`", name)
		}
	}
}
