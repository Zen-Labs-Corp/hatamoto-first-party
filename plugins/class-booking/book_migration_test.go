package main

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestBookMigrationDDL(t *testing.T) {
	raw := readFile(t, "migrations/003_book.sql")
	text := strings.ToLower(raw)
	if strings.Contains(text, "-- +goose down") {
		t.Error("003_book.sql has a Down section")
	}
	for _, m := range regexp.MustCompile(`create (unique )?(table|index)[^\n(]*`).FindAllString(text, -1) {
		if !strings.Contains(m, "if not exists") {
			t.Errorf("not idempotent: %q", m)
		}
	}
	for _, m := range regexp.MustCompile(`alter table[^\n]*`).FindAllString(text, -1) {
		if !strings.Contains(m, "add column if not exists") {
			t.Errorf("ALTER is not ADD COLUMN IF NOT EXISTS: %q", m)
		}
	}
	for _, tbl := range tables {
		if strings.Contains(text, "create table if not exists "+tbl+" (") {
			t.Errorf("003_book.sql creates %s of 001_core.sql", tbl)
		}
	}
	body := sqlLineComment.ReplaceAllString(raw, "")
	named := regexp.MustCompile(`CONSTRAINT cb_\w+ $`)
	for _, m := range regexp.MustCompile(`\b(CHECK|UNIQUE|REFERENCES|FOREIGN KEY)\b`).FindAllStringIndex(body, -1) {
		before := body[:m[0]]
		if strings.HasSuffix(before, "CREATE ") {
			continue // CREATE UNIQUE INDEX
		}
		if !named.MatchString(before) {
			t.Errorf("unnamed constraint near %.60q", body[m[0]:])
		}
	}
}

func TestPGBookMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t)
	for _, c := range [][2]string{
		{"cb_sessions", "claim_seq"}, {"cb_customers", "spend_seq"},
		{"cb_customers", "signed_in_at"}, {"cb_bookings", "reminder_queued_at"},
	} {
		n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2 AND column_name = $3`, e.schema, c[0], c[1])
		if n != 1 {
			t.Errorf("column %s.%s missing", c[0], c[1])
		}
	}
	for _, tbl := range []string{"cb_meta", "cb_rate_counters", "cb_mail_templates"} {
		n := count(t, e, `SELECT count(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`, e.schema, tbl)
		if n != 1 {
			t.Errorf("table %s missing", tbl)
		}
	}

	seed(t, e, `INSERT INTO cb_customers (email) VALUES ('a@example.test')`)
	seed(t, e, `INSERT INTO cb_terms_acceptances (customer_id, version) SELECT id, 1 FROM cb_customers`)
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO cb_terms_acceptances (customer_id, version) SELECT id, 1 FROM cb_customers`)
	pe, ok := err.(*pgconn.PgError)
	if !ok || pe.ConstraintName != "cb_terms_acceptances_version_key" {
		t.Errorf("second acceptance of one version: err = %v, want cb_terms_acceptances_version_key", err)
	}
}
