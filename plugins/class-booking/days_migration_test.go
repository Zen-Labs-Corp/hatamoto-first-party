package main

import (
	"context"
	"strings"
	"testing"
)

func TestDaysMigration(t *testing.T) {
	text := strings.ToLower(readFile(t, "migrations/010_days.sql"))
	if strings.Contains(text, "-- +goose down") || strings.Contains(text, "function") || strings.Contains(text, "trigger") {
		t.Error("010_days.sql has a Down section, function or trigger")
	}
	for _, want := range []string{
		"cb_rules_kind_chk", "cb_rules_class_kind_chk", "cb_rules_duration_chk",
		"cb_sessions_kind_chk", "cb_sessions_class_kind_chk", "cb_rooms_arrival_chk",
		"'kind:day'", "cb_bookings_refund_state_chk", "'booking_failed_refunded'",
		"alter table cb_mail_queue drop constraint if exists cb_mail_queue_kind_chk",
		"alter table cb_mail_templates drop constraint if exists cb_mail_templates_kind_chk",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("010_days.sql lacks %q", want)
		}
	}
	if strings.Contains(text, "cb_credits_kind_chk") {
		t.Error("010_days.sql touches cb_credits_kind_chk")
	}
	if strings.Count(text, "add column") != strings.Count(text, "add column if not exists") {
		t.Error("010_days.sql: an ADD COLUMN lacks IF NOT EXISTS")
	}
}

func TestPGDaysMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t) // applying twice is harmless
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Desk room', 10)`)
	room := count(t, e, `SELECT max(id) FROM cb_rooms`)

	const ruleCols = `INSERT INTO cb_rules (kind, class_id, room_id, weekday, start_local, duration_minutes, valid_from) VALUES `
	seed(t, e, ruleCols+`('day', NULL, $1, 2, '08:00', 660, current_date)`, room)
	seed(t, e, ruleCols+`('class', 'yoga', $1, 2, '08:00', 60, current_date)`, room)
	seed(t, e, `INSERT INTO cb_products (kind, name, price_cents, currency, applies_to) VALUES ('drop-in', 'Day', 2000, 'EUR', 'kind:day')`)
	seed(t, e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('booking_failed_refunded', 1)`)
	seed(t, e, `INSERT INTO cb_mail_templates (kind, subject) VALUES ('booking_failed_refunded', 's')`)

	for _, c := range []struct{ name, sql string }{
		{"class rule without a class", ruleCols + `('class', NULL, $1, 3, '08:00', 60, current_date)`},
		{"class rule of 660 minutes", ruleCols + `('class', 'yoga', $1, 3, '08:00', 660, current_date)`},
		{"day rule over 1440 minutes", ruleCols + `('day', NULL, $1, 3, '00:00', 1441, current_date)`},
		{"arrival text of 1001 characters", `UPDATE cb_rooms SET arrival_text = repeat('x', 1001) WHERE id = $1`},
	} {
		tx, err := e.pool.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(context.Background(), "SET LOCAL search_path = "+e.schema); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(context.Background(), c.sql, room); err == nil {
			t.Errorf("%s: accepted, want a check failure", c.name)
		}
		_ = tx.Rollback(context.Background())
	}
}
