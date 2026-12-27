package main

import (
	"strings"
	"testing"
)

func TestSiteMigration(t *testing.T) {
	text := strings.ToLower(readFile(t, "migrations/007_site_signin.sql"))
	if strings.Contains(text, "-- +goose down") || strings.Contains(text, "function") || strings.Contains(text, "trigger") {
		t.Error("007_site_signin.sql has a Down section, function or trigger")
	}
	for _, want := range []string{
		"create table if not exists cb_class_rules",
		"alter table cb_customers add column if not exists access_subject text null",
		"alter table cb_waitlist add column if not exists included boolean not null default false",
		"drop constraint if exists cb_bookings_source_chk",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("007_site_signin.sql lacks %q", want)
		}
	}
}

func TestPGSiteMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t) // applying twice is harmless
	for _, c := range [][2]string{{"cb_customers", "access_subject"}, {"cb_waitlist", "included"}, {"cb_class_rules", "included_tiers"}} {
		if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2 AND column_name = $3`, e.schema, c[0], c[1]); n != 1 {
			t.Errorf("%s.%s: %d columns, want 1", c[0], c[1], n)
		}
	}
	try := func(q string) error {
		ctx := t.Context()
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, q)
		return err
	}
	for _, q := range []string{
		`INSERT INTO cb_class_rules (class_id, booking) VALUES ('c1', 'bad')`,
		`INSERT INTO cb_class_rules (class_id, who) VALUES ('c1', 'bad')`,
		`INSERT INTO cb_class_rules (class_id) VALUES ('')`,
	} {
		if err := try(q); err == nil || !strings.Contains(err.Error(), "23514") {
			t.Errorf("want a check violation for %s, got %v", q, err)
		}
	}
	if err := try(`INSERT INTO cb_class_rules (class_id) VALUES ('c1')`); err != nil {
		t.Errorf("default rule row: %v", err)
	}
}
