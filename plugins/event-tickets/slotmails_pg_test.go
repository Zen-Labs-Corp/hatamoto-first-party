package main

import (
	"fmt"
	"strings"
	"testing"
)

// slotOrder adds a paid order with one active ticket on the slot (null = a 0.6
// event order), created two days ago.
func slotOrder(t *testing.T, d *pgDB, entity, email string, slot any, code string) {
	t.Helper()
	d.sql(t, fmt.Sprintf(`WITH o AS (INSERT INTO orders (event_id, name, email, status, slot_id, created_at)
  VALUES ('%s', 'Ana', '%s', 'paid', %v, now() - interval '2 days') RETURNING id)
INSERT INTO attendees (order_id, event_id, type_id, code, slot_id) SELECT id, '%s', (SELECT min(id) FROM ticket_types), '%s', %v FROM o;`,
		entity, email, slot, entity, code, slot))
}

// ISC-16: one guest with bookings on two times gets a mail for each, keyed by
// slots.id; 0.6 events keep ref_id 0.
func TestPGSlotMailsKeyedBySlot(t *testing.T) {
	for _, kind := range []string{"reminder", "thanks"} {
		t.Run(kind, func(t *testing.T) {
			d := needPG(t)
			d.applyMigrations(t, "")
			d.install(t, `{}`)
			// reminder: starts in 10 h; thanks: ended 1 h ago.
			start, end := "now() + interval '10 hours'", "now() + interval '12 hours'"
			evStart, evEnd := "now() + interval '10 hours'", "now() + interval '12 hours'"
			if kind == "thanks" {
				start, end = "now() - interval '3 hours'", "now() - interval '1 hour'"
				evStart, evEnd = start, end
			}
			d.sql(t, fmt.Sprintf(`INSERT INTO events (entity_id, name) VALUES ('e-slot', 'Walk');
INSERT INTO events (entity_id, name, starts_at, ends_at) VALUES ('e-old', 'Gig', %s, %s);
INSERT INTO ticket_types (event_id, name, capacity) VALUES ('e-slot', 'Adult', 100);
INSERT INTO slots (entity_id, starts_at, ends_at, capacity) VALUES ('e-slot', %s, %s, 8), ('e-slot', (%s) + interval '1 hour', (%s) + interval '1 hour', 8);`,
				evStart, evEnd, start, end, start, end))
			slotOrder(t, d, "e-slot", "ana@example.org", "(SELECT min(id) FROM slots)", "c1")
			slotOrder(t, d, "e-slot", "ana@example.org", "(SELECT max(id) FROM slots)", "c2")
			slotOrder(t, d, "e-old", "ana@example.org", "NULL", "c3")
			a := defaultAutomations()
			a.Reminder, a.Thanks, a.ReminderHours = true, true, 24

			run := func() {
				if kind == "reminder" {
					fanoutSlotReminders(a, neverOver)
					fanoutReminders(a, neverOver)
				} else {
					fanoutSlotThanks(a, neverOver)
					fanoutThanks(a, neverOver)
				}
			}
			run()
			rows := d.sql(t, fmt.Sprintf(`SELECT string_agg(ref_id || ':' || event_id, ',' ORDER BY ref_id, event_id) FROM email_sends WHERE kind = '%s';`, kind))
			want := "0:e-old," + d.sql(t, `SELECT min(id) || ':e-slot,' || max(id) || ':e-slot' FROM slots;`)
			if strings.TrimSpace(rows) != strings.TrimSpace(want) {
				t.Errorf("sends %q, want %q", rows, want)
			}
			run()
			if n := atoi(t, d.sql(t, `SELECT count(*) FROM email_sends;`)); n != 3 {
				t.Errorf("second run: %d rows, want 3", n)
			}
		})
	}
}
