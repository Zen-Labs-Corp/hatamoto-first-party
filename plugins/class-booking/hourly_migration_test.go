package main

import (
	"context"
	"strings"
	"testing"
)

func TestHourlyMigration(t *testing.T) {
	text := strings.ToLower(readFile(t, "migrations/011_hourly.sql"))
	if strings.Contains(text, "-- +goose down") || strings.Contains(text, "function") || strings.Contains(text, "trigger") || strings.Contains(text, "create extension") {
		t.Error("011_hourly.sql has a Down section, function, trigger or extension")
	}
	for _, want := range []string{
		"cb_room_hours_minmax_chk", "cb_room_hours_entry_key", "cb_room_blocks_time_chk",
		"cb_bookings_target_chk", "cb_bookings_room_time_idx",
		"alter table cb_purchases alter column product_id drop not null",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("011_hourly.sql lacks %q", want)
		}
	}
	if strings.Contains(text, "cb_mail_queue_kind_chk") || strings.Contains(text, "cb_credits_kind_chk") {
		t.Error("011_hourly.sql touches a mail or credit kind check")
	}
	if strings.Count(text, "add column") != strings.Count(text, "add column if not exists") {
		t.Error("011_hourly.sql: an ADD COLUMN lacks IF NOT EXISTS")
	}
}

func TestPGHourlyMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t) // applying twice is harmless
	ctx := context.Background()
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio', 10)`)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Boardroom', 8)`)
	room := count(t, e, `SELECT min(id) FROM cb_rooms`)
	other := count(t, e, `SELECT max(id) FROM cb_rooms`)
	seed(t, e, `INSERT INTO cb_customers (email) VALUES ('a@example.com')`)
	seed(t, e, `INSERT INTO cb_products (kind, name, price_cents, currency, applies_to) VALUES ('drop-in', 'Day', 2000, 'EUR', 'all')`)
	seed(t, e, `INSERT INTO cb_room_hours (room_id, entry_id) VALUES ($1, 'space-1')`, room)
	seed(t, e, `INSERT INTO cb_room_hours (room_id) VALUES ($1)`, other)
	cust := count(t, e, `SELECT max(id) FROM cb_customers`)
	prod := count(t, e, `SELECT max(id) FROM cb_products`)
	seed(t, e, `INSERT INTO cb_sessions (class_id, room_id, starts_at, ends_at, capacity) VALUES ('yoga', $1, now(), now() + interval '1 hour', 10)`, room)
	sess := count(t, e, `SELECT max(id) FROM cb_sessions`)

	const bk = `INSERT INTO cb_bookings (session_id, room_id, customer_id, starts_at, ends_at, status, source) VALUES `
	const span = `now(), now() + interval '1 hour', 'booked', 'card')`
	// Failing statements run in a rolled-back transaction.
	reject := func(name, sql string, args ...any) {
		t.Helper()
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, args...); err == nil {
			t.Errorf("%s: accepted, want a failure", name)
		}
	}
	reject("booking with a session and a room", bk+`($1, $2, $3, `+span, sess, room, cust)
	reject("booking with neither", bk+`(NULL, NULL, $1, `+span, cust)
	reject("hours min above max", `UPDATE cb_room_hours SET min_minutes = 90, max_minutes = 60 WHERE room_id = $1`, room)
	reject("step of 45 minutes", `UPDATE cb_room_hours SET step_minutes = 45 WHERE room_id = $1`, room)
	reject("two rooms on one entry", `UPDATE cb_room_hours SET entry_id = 'space-1' WHERE room_id = $1`, other)
	reject("block ending with its start", `INSERT INTO cb_room_blocks (room_id, starts_at, ends_at) VALUES ($1, now(), now())`, room)

	seed(t, e, bk+`(NULL, $1, $2, `+span, room, cust)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency) VALUES ($1, NULL, 5000, 'EUR')`, cust)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency) VALUES ($1, $2, 2000, 'EUR')`, cust, prod)
	seed(t, e, `INSERT INTO cb_room_blocks (room_id, starts_at, ends_at) VALUES ($1, now(), now() + interval '1 hour')`, other)

	// A room booking keeps its room; a room with none loses hours and blocks with it.
	reject("deleting a room with a booking", `DELETE FROM cb_rooms WHERE id = $1`, room)
	seed(t, e, `DELETE FROM cb_rooms WHERE id = $1`, other)
	if n := count(t, e, `SELECT count(*) FROM cb_room_hours WHERE room_id = $1`, other); n != 0 {
		t.Errorf("hours survive their room: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_room_blocks WHERE room_id = $1`, other); n != 0 {
		t.Errorf("blocks survive their room: %d", n)
	}
}
