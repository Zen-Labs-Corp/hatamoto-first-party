package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRegisterMigration(t *testing.T) {
	text := strings.ToLower(readFile(t, "migrations/009_register.sql"))
	if strings.Contains(text, "-- +goose down") || strings.Contains(text, "function") || strings.Contains(text, "trigger") {
		t.Error("009_register.sql has a Down section, function or trigger")
	}
	for _, want := range []string{
		"create table if not exists cb_instructor_emails",
		"create table if not exists cb_register",
		"cb_instructor_emails_pkey", "cb_instructor_emails_id_chk", "cb_instructor_emails_email_chk",
		"cb_register_session_fk", "cb_register_booking_fk", "cb_register_attendee_fk",
		"cb_register_walkin_chk", "cb_register_mark_chk", "cb_register_shape_chk",
		"create unique index if not exists cb_register_attendee_key",
		"create unique index if not exists cb_register_booking_key",
		"create unique index if not exists cb_register_walkin_key",
		"create index if not exists cb_register_session_idx",
		"add column if not exists register_mailed_to text null",
		"add column if not exists register_mailed_at timestamptz null",
		"alter table cb_mail_queue drop constraint if exists cb_mail_queue_kind_chk",
		"alter table cb_mail_templates drop constraint if exists cb_mail_templates_kind_chk",
		"'register_link'",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("009_register.sql lacks %q", want)
		}
	}
	if strings.Count(text, "add column") != strings.Count(text, "add column if not exists") {
		t.Error("009_register.sql: an ADD COLUMN lacks IF NOT EXISTS")
	}
}

func TestPGRegisterMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t) // applying twice is harmless
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio A', 10)`)
	start := time.Now().Add(48 * time.Hour)
	sid := seedSession(t, e, "yoga", 10, start)
	seedBooking(t, e, sid, "booked", "")
	bid := count(t, e, `SELECT max(id) FROM cb_bookings`)

	for _, mark := range []string{"present", "late"} {
		seed(t, e, `INSERT INTO cb_register (session_id, booking_id, mark) VALUES ($1, $2, $3)
			ON CONFLICT (booking_id) WHERE booking_id IS NOT NULL AND attendee_id IS NULL DO UPDATE SET mark = EXCLUDED.mark`, sid, bid, mark)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_register WHERE booking_id = $1 AND mark = 'late'`, bid); n != 1 {
		t.Errorf("booking marks: %d rows with the last mark, want 1", n)
	}
	for i := 0; i < 2; i++ {
		seed(t, e, `INSERT INTO cb_register (session_id, walkin_name, mark) VALUES ($1, $2, 'present')
			ON CONFLICT (session_id, lower(walkin_name)) WHERE walkin_name IS NOT NULL DO NOTHING`, sid, []string{"Sam K.", "sam k."}[i])
	}
	if n := count(t, e, `SELECT count(*) FROM cb_register WHERE walkin_name IS NOT NULL`); n != 1 {
		t.Errorf("walk-ins: %d rows, want 1", n)
	}
	seed(t, e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('register_link', 1)`)

	for _, c := range []struct {
		name, sql string
		args      []any
	}{
		{"shape (booking and walk-in)", `INSERT INTO cb_register (session_id, booking_id, walkin_name, mark) VALUES ($1, $2, 'Zed', 'present')`, []any{sid, bid}},
		{"mark", `INSERT INTO cb_register (session_id, walkin_name, mark) VALUES ($1, 'Zed', 'maybe')`, []any{sid}},
	} {
		tx, err := e.pool.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(context.Background(), "SET LOCAL search_path = "+e.schema); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(context.Background(), c.sql, c.args...); err == nil {
			t.Errorf("%s: insert accepted, want a check failure", c.name)
		}
		_ = tx.Rollback(context.Background())
	}
}
