package main

import (
	"context"
	"strings"
	"testing"
)

func TestAllowanceMigration(t *testing.T) {
	text := strings.ToLower(readFile(t, "migrations/012_allowances.sql"))
	if strings.Contains(text, "-- +goose down") || strings.Contains(text, "function") || strings.Contains(text, "trigger") || strings.Contains(text, "create extension") {
		t.Error("012_allowances.sql has a Down section, function, trigger or extension")
	}
	for _, want := range []string{
		"cb_plan_grants_pkey", "cb_grant_runs_invoice_key", "cb_discounts_percent_chk",
		"cb_credits_kind_chk", "cb_credits_plan_spend_key", "cb_credits_plan_return_key",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("012_allowances.sql lacks %q", want)
		}
	}
	if strings.Contains(text, "cb_credits_reason_chk") || strings.Contains(text, "update cb_credits") || strings.Contains(text, "delete from cb_credits") {
		t.Error("012_allowances.sql touches the credit reasons or edits the ledger")
	}
	if strings.Count(text, "add column") != strings.Count(text, "add column if not exists") {
		t.Error("012_allowances.sql: an ADD COLUMN lacks IF NOT EXISTS")
	}
}

func TestPGAllowanceMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t) // applying twice is harmless
	ctx := context.Background()
	seed(t, e, `INSERT INTO cb_customers (email) VALUES ('a@example.com')`)
	seed(t, e, `INSERT INTO cb_products (kind, name, price_cents, currency, applies_to) VALUES ('membership', 'Plan', 9000, 'EUR', 'all')`)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Studio', 10)`)
	cust := count(t, e, `SELECT max(id) FROM cb_customers`)
	prod := count(t, e, `SELECT max(id) FROM cb_products`)
	room := count(t, e, `SELECT max(id) FROM cb_rooms`)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency) VALUES ($1, $2, 9000, 'EUR')`, cust, prod)
	purchase := count(t, e, `SELECT max(id) FROM cb_purchases`)
	seed(t, e, `INSERT INTO cb_memberships (customer_id, product_id, stripe_subscription_id, status) VALUES ($1, $2, 'sub_1', 'active')`, cust, prod)
	member := count(t, e, `SELECT max(id) FROM cb_memberships`)
	seed(t, e, `INSERT INTO cb_bookings (room_id, customer_id, starts_at, ends_at, status, source) VALUES ($1, $2, now(), now() + interval '1 hour', 'booked', 'membership')`, room, cust)
	booking := count(t, e, `SELECT max(id) FROM cb_bookings`)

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
	const credit = `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, booking_id) VALUES ($1, $2, $3, $4, $5, $6)`
	seed(t, e, credit, cust, "day", 6, "purchase", purchase, nil)
	seed(t, e, credit, cust, "hour", 240, "purchase", purchase, nil)
	seed(t, e, credit, cust, "session", 3, "purchase", purchase, nil)
	reject("kind x", credit, cust, "x", 1, "purchase", purchase, nil)

	seed(t, e, credit, cust, "hour", -60, "booking", purchase, booking)
	reject("a second plan spend for one booking", credit, cust, "hour", -30, "booking", purchase, booking)
	seed(t, e, credit, cust, "hour", 60, "cancel", purchase, booking)
	reject("a second plan give-back for one booking", credit, cust, "hour", 60, "cancel", purchase, booking)

	seed(t, e, `INSERT INTO cb_grant_runs (invoice_id, membership_id, purchase_id, period_end) VALUES ('in_1', $1, $2, now() + interval '30 days')`, member, purchase)
	reject("one invoice granting twice", `INSERT INTO cb_grant_runs (invoice_id, membership_id, purchase_id, period_end) VALUES ('in_1', $1, $2, now())`, member, purchase)

	seed(t, e, `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'day', NULL)`, prod)
	reject("a plan grant of kind session", `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'session', 1)`, prod)
	reject("a plan grant of 0", `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'hour', 0)`, prod)
	reject("a second grant of one kind", `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'day', 2)`, prod)
	reject("a discount of 0 percent", `INSERT INTO cb_discounts (product_id, applies_to, percent) VALUES ($1, 'room', 0)`, prod)
	reject("a discount of 101 percent", `INSERT INTO cb_discounts (product_id, applies_to, percent) VALUES ($1, 'room', 101)`, prod)
	seed(t, e, `INSERT INTO cb_discounts (product_id, applies_to, percent) VALUES ($1, 'room', 30)`, prod)
	reject("member info over 2000", `UPDATE cb_products SET member_info = repeat('x', 2001) WHERE id = $1`, prod)
	reject("negative allowance used", `UPDATE cb_bookings SET allowance_used = -1 WHERE id = $1`, booking)
	reject("negative charged amount", `UPDATE cb_purchases SET charged_cents = -1 WHERE id = $1`, purchase)
	if n := count(t, e, `SELECT allowance_used FROM cb_bookings WHERE id = $1`, booking); n != 0 {
		t.Errorf("allowance_used default = %d", n)
	}
}
