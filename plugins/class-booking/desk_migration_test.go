package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestDeskMigration(t *testing.T) {
	raw := readFile(t, "migrations/005_desk.sql")
	text := strings.ToLower(raw)
	if strings.Contains(text, "-- +goose down") {
		t.Error("005_desk.sql has a Down section")
	}
	if strings.Contains(text, "create table") || strings.Contains(text, "function") || strings.Contains(text, "trigger") {
		t.Error("005_desk.sql creates a table, function or trigger")
	}
	for _, m := range regexp.MustCompile(`create (unique )?index[^\n(]*`).FindAllString(text, -1) {
		if !strings.Contains(m, "if not exists") {
			t.Errorf("not idempotent: %q", m)
		}
	}
	for _, m := range regexp.MustCompile(`alter table[^\n]*`).FindAllString(text, -1) {
		if !strings.HasPrefix(m, "alter table cb_purchases ") {
			t.Errorf("unexpected ALTER: %q", m)
		}
	}
	for _, name := range []string{"cb_purchases_desk_key ", "cb_purchases_desk_key_chk"} {
		if !strings.Contains(text, name) {
			t.Errorf("005_desk.sql lacks %q", name)
		}
	}
	if strings.Contains(text, "cb_bookings") {
		t.Error("005_desk.sql touches cb_bookings: paid at desk lives in purchases and the ledger")
	}
}

func TestPGDeskMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t) // applying twice is harmless
	for _, key := range []string{"short", "has space in the key 1234"} {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO `+e.schema+`.cb_purchases (product_id, amount_cents, currency, method, status, desk_key) VALUES (1, 100, 'EUR', 'cash', 'paid', $1)`, key); err == nil || !strings.Contains(err.Error(), "cb_purchases_desk_key_chk") {
			t.Errorf("desk_key %q: want the check to refuse it, got %v", key, err)
		}
	}
}
