package main

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// kindList returns the quoted kinds of the first "kind IN (...)" after marker.
func kindList(t *testing.T, text, marker string) []string {
	t.Helper()
	i := strings.Index(text, marker)
	if i < 0 {
		t.Fatalf("%q not found", marker)
	}
	m := regexp.MustCompile(`kind IN \(([^)]*)\)`).FindStringSubmatch(text[i:])
	if m == nil {
		t.Fatalf("no kind list after %q", marker)
	}
	return regexp.MustCompile(`'([a-z_]+)'`).FindAllString(m[1], -1)
}

func TestPayMigrationDDL(t *testing.T) {
	raw := readFile(t, "migrations/004_pay.sql")
	text := strings.ToLower(raw)
	if strings.Contains(text, "-- +goose down") {
		t.Error("004_pay.sql has a Down section")
	}
	for _, m := range regexp.MustCompile(`create (unique )?(table|index)[^\n(]*`).FindAllString(text, -1) {
		if !strings.Contains(m, "if not exists") {
			t.Errorf("not idempotent: %q", m)
		}
	}
	for _, m := range regexp.MustCompile(`alter table[^\n]*`).FindAllString(text, -1) {
		switch {
		case strings.Contains(m, "add column if not exists"):
		case strings.HasPrefix(m, "alter table cb_mail_templates drop constraint if exists cb_mail_templates_kind_chk"):
		case strings.HasPrefix(m, "alter table cb_mail_templates add constraint cb_mail_templates_kind_chk "):
		default:
			t.Errorf("unexpected ALTER: %q", m)
		}
	}
	for _, tbl := range tables {
		if strings.Contains(text, "create table if not exists "+tbl+" (") {
			t.Errorf("004_pay.sql creates %s of 001_core.sql", tbl)
		}
	}
	if strings.Contains(text, "function") || strings.Contains(text, "trigger") {
		t.Error("004_pay.sql defines a function or trigger")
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
	want := kindList(t, readMigration(t), "cb_mail_queue_kind_chk")
	got := kindList(t, raw, "cb_mail_templates_kind_chk CHECK")
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("template kinds %v, want the queue kinds %v", got, want)
	}
}

func TestPGPayMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t)
	e.migrate(t) // applying twice is harmless
	for _, c := range [][2]string{
		{"cb_products", "stripe_product_id"}, {"cb_products", "stripe_price_key"},
		{"cb_purchases", "credits"}, {"cb_purchases", "validity_days"},
		{"cb_purchases", "stripe_payment_intent_id"}, {"cb_purchases", "stripe_invoice_id"},
		{"cb_purchases", "membership_id"}, {"cb_purchases", "checkout_url"},
		{"cb_purchases", "checkout_expires_at"},
		{"cb_memberships", "cancel_at_period_end"}, {"cb_memberships", "stripe_event_at"},
	} {
		n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2 AND column_name = $3`, e.schema, c[0], c[1])
		if n != 1 {
			t.Errorf("column %s.%s missing", c[0], c[1])
		}
	}

	seed(t, e, `INSERT INTO cb_customers (email) VALUES ('a@example.test')`)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency) VALUES ('Sample Pack', 'pack', 1000, 'EUR')`)
	seed(t, e, `INSERT INTO cb_mail_templates (kind) VALUES ('purchase_receipt')`)
	ins := `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, stripe_invoice_id) SELECT c.id, p.id, 1000, 'EUR', 'stripe', 'paid', 'in_test1' FROM cb_customers c, cb_products p`
	seed(t, e, ins)
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, ins)
	pe, ok := err.(*pgconn.PgError)
	if !ok || pe.ConstraintName != "cb_purchases_invoice_key" {
		t.Errorf("second purchase of one invoice: err = %v, want cb_purchases_invoice_key", err)
	}
}
