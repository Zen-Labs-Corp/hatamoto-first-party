package main

import (
	"strings"
	"testing"
)

func TestDeskProductMigration(t *testing.T) {
	raw := readFile(t, "migrations/006_desk_product.sql")
	text := strings.ToLower(raw)
	if strings.Contains(text, "-- +goose down") {
		t.Error("006_desk_product.sql has a Down section")
	}
	if strings.Contains(text, "create table") || strings.Contains(text, "function") || strings.Contains(text, "trigger") {
		t.Error("006_desk_product.sql creates a table, function or trigger")
	}
	if !strings.Contains(text, "alter table cb_bookings add column if not exists desk_product_id bigint null") {
		t.Error("006_desk_product.sql does not add a nullable desk_product_id")
	}
}

func TestPGDeskProductMigration(t *testing.T) {
	e := openPG(t)
	e.migrate(t) // applying twice is harmless
	if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = $1 AND table_name = 'cb_bookings' AND column_name = 'desk_product_id' AND is_nullable = 'YES'`, e.schema); n != 1 {
		t.Errorf("cb_bookings.desk_product_id: %d nullable columns, want 1", n)
	}
}
