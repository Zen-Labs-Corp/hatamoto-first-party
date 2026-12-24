package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestHoldClientsMigrationShape(t *testing.T) {
	sql := readFileT(t, "migrations/008_hold_clients.sql")
	for _, want := range []string{
		"PRIMARY KEY (kind, key_hash)",
		"CHECK (kind IN ('addr', 'net'))",
		"length(key_hash) = 32",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("008_hold_clients.sql lacks %q", want)
		}
	}
	if regexp.MustCompile(`(?i)tour|guide|departure`).MatchString(sql) {
		t.Error("008_hold_clients.sql uses a kit-specific word")
	}
	if regexp.MustCompile(`(?im)^\s+(email|address|ip)\s`).MatchString(sql) {
		t.Error("008_hold_clients.sql has a column for personal data")
	}
}

// TestPGMigration008On072Schema: a 0.7.2 database with a pending time booking
// keeps every row through migration 008, and a hold still works afterwards.
func TestPGMigration008On072Schema(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "007")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e-slot', 'Walk');
INSERT INTO schedules (entity_id, starts_on, weekdays, times, duration_minutes, capacity, time_zone, notice_hours, min_party, max_party)
VALUES ('e-slot', current_date, '{1,2,3,4,5,6,7}', '[{"at":"18:00"}]', 90, 8, 'UTC', 0, 1, NULL);
INSERT INTO slots (entity_id, schedule_id, starts_at, ends_at, capacity, taken)
VALUES ('e-slot', (SELECT min(id) FROM schedules), now() + interval '2 days', now() + interval '2 days 3 hours', 8, 2);
INSERT INTO ticket_types (event_id, name, capacity, price_cents) VALUES ('e-slot', 'adult', 1000, 1000);
INSERT INTO orders (event_id, name, email, pay_code, slot_id) SELECT 'e-slot', 'A', 'a@example.org', 'pay-old', id FROM slots;
INSERT INTO attendees (order_id, event_id, type_id, code, slot_id, places)
SELECT o.id, 'e-slot', t.id, 'old-0', o.slot_id, 2 FROM orders o, ticket_types t;`)
	d.applyMigrations(t, "")
	for stmt, want := range map[string]string{
		`SELECT count(*) FROM orders;`:       "1",
		`SELECT count(*) FROM attendees;`:    "1",
		`SELECT count(*) FROM slots;`:        "1",
		`SELECT taken FROM slots;`:           "2",
		`SELECT count(*) FROM hold_clients;`: "0",
	} {
		if got := d.sql(t, stmt); got != want {
			t.Errorf("%s = %s, want %s", stmt, got, want)
		}
	}
	d.install(t, `{}`)
	f := &slotFix{d: d, types: map[string]typeSpec{"adult": adultType}, ids: map[string]int64{"adult": d.id(t, `SELECT id FROM ticket_types;`)}}
	slot := d.id(t, `SELECT id FROM slots;`)
	res, err := holdSlot(f.cart(slot, "new", "stripe", item{"adult", 1}))
	if err != nil || res.OrderID == nil {
		t.Fatalf("holdSlot after 008: %+v, %v", res, err)
	}
}
