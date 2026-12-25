package main

import (
	"context"
	"strings"
	"testing"
)

func TestHomesMigrationShape(t *testing.T) {
	const file = "migrations/007_homes.sql"
	if got := createdTables(t, file); len(got) != 0 {
		t.Errorf("007 creates tables %v, it only alters", got)
	}
	text := sqlLineComment.ReplaceAllString(readFile(t, file), "")
	for _, s := range []string{
		"stay_room_types ADD COLUMN stay_kind text NOT NULL DEFAULT 'room'",
		"stay_room_types ADD COLUMN turnover_nights int NOT NULL DEFAULT 0",
		"weekly_discount_percent int NOT NULL DEFAULT 0",
		"monthly_discount_percent int NOT NULL DEFAULT 0",
		"balance_days_before int NOT NULL DEFAULT 30",
		"ADD COLUMN arrival_days smallint", "ADD COLUMN departure_days smallint",
		"DROP CONSTRAINT stay_restrictions_min_stay_check", "stay_restrictions_min_stay CHECK (min_stay IS NULL OR min_stay BETWEEN 1 AND 90)",
		"DROP CONSTRAINT stay_holds_check", "stay_holds_nights CHECK (check_out > check_in AND check_out - check_in <= 90)",
		"stay_units ADD COLUMN hold_seq bigint NOT NULL DEFAULT 0",
		"ADD COLUMN balance_due date", "ADD COLUMN balance_paid_at timestamptz", "ADD COLUMN balance_reminded smallint NOT NULL DEFAULT 0",
		"stay_payments ADD COLUMN kind text NOT NULL DEFAULT 'deposit'",
		"ADD COLUMN fail_count int NOT NULL DEFAULT 0", "ADD COLUMN alerted_at timestamptz",
		"'outlook', 'icloud'", "'owner_balance_unpaid'",
	} {
		if !strings.Contains(text, s) {
			t.Errorf("007 lacks %s", s)
		}
	}
	for _, s := range []string{"CREATE FUNCTION", "CREATE TRIGGER", "stay_info"} {
		if strings.Contains(strings.ToUpper(text), strings.ToUpper(s)) {
			t.Errorf("007 must not contain %s", s)
		}
	}
	if contract := readFile(t, "CONTRACT.md"); !strings.Contains(contract, "`007_homes.sql`") {
		t.Error("CONTRACT.md does not name 007_homes.sql")
	}
}

// tryExec runs one statement in the test schema and returns its error.
func tryExec(t *testing.T, e *pgEnvT, sql string, args ...any) error {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// The auto-generated constraint names that 007 drops must exist, and the new ones must bite.
func TestPGHomesMigration(t *testing.T) {
	e := openPG(t)
	roomType, planID := pgFixture(t, e, 1)
	unit := count(t, e, `SELECT id FROM stay_units LIMIT 1`)

	const insHold = `INSERT INTO stay_holds (code, unit_id, room_type_id, rate_plan_id, check_in, check_out, adults, expires_at, nights_held)
	  VALUES ($1, $2, $3, $4, '2027-06-01', $5::date, 2, now() + interval '1 hour', $6)`
	if err := tryExec(t, e, insHold, "hold-0060", unit, roomType, planID, "2027-07-31", 60); err != nil {
		t.Errorf("a 60-night hold: %v", err)
	}
	err := tryExec(t, e, insHold, "hold-0091", unit, roomType, planID, "2027-09-01", 92)
	if err == nil || !strings.Contains(err.Error(), "stay_holds_nights") {
		t.Errorf("a 92-night hold: %v, want stay_holds_nights", err)
	}

	const insRule = `INSERT INTO stay_restrictions (room_type_id, first_night, last_night, min_stay) VALUES ($1, '2027-06-01', '2027-06-30', $2)`
	if err := tryExec(t, e, insRule, roomType, 60); err != nil {
		t.Errorf("min_stay 60: %v", err)
	}
	err = tryExec(t, e, insRule, roomType, 91)
	if err == nil || !strings.Contains(err.Error(), "stay_restrictions_min_stay") {
		t.Errorf("min_stay 91: %v, want stay_restrictions_min_stay", err)
	}
	for _, mask := range []int{0, 127} {
		if err := tryExec(t, e, `INSERT INTO stay_restrictions (first_night, last_night, arrival_days, departure_days) VALUES ('2027-06-01', '2027-06-30', $1, $1)`, mask); err != nil {
			t.Errorf("weekday mask %d: %v", mask, err)
		}
	}
	if err := tryExec(t, e, `INSERT INTO stay_restrictions (first_night, last_night, arrival_days) VALUES ('2027-06-01', '2027-06-30', 128)`); err == nil {
		t.Error("weekday mask 128 accepted")
	}

	if n := count(t, e, `SELECT count(*) FROM stay_room_types WHERE id = $1 AND stay_kind = 'room' AND turnover_nights = 0`, roomType); n != 1 {
		t.Errorf("a room type without the new columns is not a room with no turnover (%d)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_units WHERE hold_seq = 0`); n != 1 {
		t.Errorf("hold_seq default: %d units at 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_rate_plans WHERE weekly_discount_percent = 0 AND monthly_discount_percent = 0 AND balance_days_before = 30`); n != 1 {
		t.Errorf("rate plan defaults: %d", n)
	}
	for name, sql := range map[string]string{
		"stay_kind":        `UPDATE stay_room_types SET stay_kind = 'villa'`,
		"turnover_nights":  `UPDATE stay_room_types SET turnover_nights = 4`,
		"weekly discount":  `UPDATE stay_rate_plans SET weekly_discount_percent = 91`,
		"monthly discount": `UPDATE stay_rate_plans SET monthly_discount_percent = -1`,
	} {
		if err := tryExec(t, e, sql); err == nil {
			t.Errorf("%s: an out-of-range value is accepted", name)
		}
	}
	if err := tryExec(t, e, `UPDATE stay_room_types SET stay_kind = 'entire_place', turnover_nights = 3`); err != nil {
		t.Errorf("home with turnover 3: %v", err)
	}
	for _, ch := range []string{"outlook", "icloud"} {
		if err := tryExec(t, e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail) VALUES ($1, $2, 'https://x.example/a', 'x.example', 'a')`, roomType, ch); err != nil {
			t.Errorf("feed channel %s: %v", ch, err)
		}
	}
	if err := tryExec(t, e, `INSERT INTO stay_email_templates (kind, subject, body) VALUES ('guide_ready', 's', 'b')`); err != nil {
		t.Errorf("guide_ready template: %v", err)
	}
	if err := tryExec(t, e, `INSERT INTO stay_email_templates (kind, subject, body) VALUES ('other', 's', 'b')`); err == nil {
		t.Error("an unknown template kind is accepted")
	}
}
