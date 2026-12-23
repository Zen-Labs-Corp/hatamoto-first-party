package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Core refuses a migration file when any statement is not a plain
// select/insert/update/delete/with/values or a create/alter/drop of a table,
// index, view, sequence or type (and refuses a few words anywhere). Its fake
// host does not run that check, so this test copies the rule. Keep the lists
// in sync with the guard in core (backend/internal/pluginhost/sqlguard.go:
// bannedWord, bannedPrefix, ddlObject and the INTO rule).
var (
	sqlLineComment = regexp.MustCompile(`--[^\n]*`)
	sqlLiteral     = regexp.MustCompile(`'(?:[^']|'')*'`)
	sqlWord        = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
)

func TestMigrationsPassCoreGuard(t *testing.T) {
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	dml := map[string]bool{"select": true, "insert": true, "update": true, "delete": true, "with": true, "values": true}
	ddl := map[string]bool{"create": true, "alter": true, "drop": true}
	obj := map[string]bool{"table": true, "index": true, "view": true, "sequence": true, "type": true}
	banned := map[string]bool{
		"set_config": true, "current_setting": true, "copy": true, "public": true,
		"information_schema": true, "session_user": true,
		"lo_import": true, "lo_export": true, "lo_get": true, "lo_put": true, "lo_open": true,
		"lo_create": true, "lo_creat": true, "lo_unlink": true, "lo_from_bytea": true,
		"loread": true, "lowrite": true,
		"ts_stat": true, "ts_rewrite": true,
	}
	bannedPrefix := []string{"pg_", "dblink", "query_to_xml", "cursor_to_xml", "table_to_xml", "schema_to_xml", "database_to_xml"}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		body := sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(string(raw), ""), "''")
		for _, stmt := range strings.Split(body, ";") {
			words := sqlWord.FindAllString(strings.ToLower(stmt), -1)
			if len(words) == 0 {
				continue
			}
			first := words[0]
			switch {
			case dml[first]:
			case ddl[first]:
				i := 1
				for i < len(words) && (words[i] == "unique" || words[i] == "materialized" || words[i] == "concurrently") {
					i++
				}
				if i >= len(words) || !obj[words[i]] {
					t.Errorf("%s: %q: only tables, indexes, views, sequences and types may be created, altered or dropped", f, stmt)
				}
			default:
				t.Errorf("%s: %q statements are refused by core's migration guard: %.60q", f, first, strings.TrimSpace(stmt))
			}
			for i, w := range words {
				refused := banned[w]
				for _, p := range bannedPrefix {
					refused = refused || strings.HasPrefix(w, p)
				}
				if refused {
					t.Errorf("%s: word %q is refused by core's migration guard", f, w)
				}
				if w == "into" && (i == 0 || words[i-1] != "insert") { // INTO is only INSERT INTO
					t.Errorf("%s: SELECT INTO is refused by core's migration guard: %.60q", f, strings.TrimSpace(stmt))
				}
			}
		}
	}
}

// migrationText returns the concatenated text of all migration files.
func migrationText(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	var b strings.Builder
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
	}
	return b.String()
}

func TestScaffoldTables(t *testing.T) {
	text := migrationText(t)
	for _, tbl := range []string{
		"sbk_meta", "sbk_staff", "sbk_hours", "sbk_time_off", "sbk_resources", "sbk_services",
		"sbk_staff_services", "sbk_service_resources", "sbk_clients", "sbk_bookings",
		"sbk_booking_items", "sbk_cells", "sbk_holds", "sbk_blocks", "sbk_mail_queue", "sbk_audit",
	} {
		if !strings.Contains(text, "CREATE TABLE "+tbl+" (") {
			t.Errorf("no migration creates %s", tbl)
		}
	}
	files, _ := filepath.Glob("migrations/*.sql")
	for _, f := range files {
		switch f {
		case "migrations/001_scaffold.sql", "migrations/003_book.sql", "migrations/004_pay.sql", "migrations/005_vouchers.sql", "migrations/006_desk.sql", "migrations/007_visits.sql", "migrations/008_mode.sql":
		default:
			t.Errorf("unexpected migration %s (002 belongs to other parts)", f)
		}
	}
}

// TestBookTables: 003 only appends; the book part's table and constraints exist.
func TestBookTables(t *testing.T) {
	raw, err := os.ReadFile("migrations/003_book.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "CREATE TABLE sbk_test_records (") {
		t.Error("003 does not create sbk_test_records")
	}
	for _, name := range []string{
		"sbk_bookings_secret_hex", "sbk_bookings_secret_key", "sbk_bookings_hold_key", "sbk_mail_queue_kind_ref_key",
	} {
		if !strings.Contains(text, "CONSTRAINT "+name+" ") {
			t.Errorf("no CONSTRAINT %s in 003", name)
		}
	}
	if strings.Contains(text, "DROP ") {
		t.Error("003 must only append")
	}
}

// TestPayTables: 004 only appends; the pay part's tables, columns and named
// constraints exist.
func TestPayTables(t *testing.T) {
	raw, err := os.ReadFile("migrations/004_pay.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, tbl := range []string{"sbk_payments", "sbk_webhook_events"} {
		if !strings.Contains(text, "CREATE TABLE "+tbl+" (") {
			t.Errorf("004 does not create %s", tbl)
		}
	}
	for _, name := range []string{"sbk_payments_session_key", "sbk_payments_fee_once"} {
		if !strings.Contains(text, name+" ") {
			t.Errorf("no %s in 004", name)
		}
	}
	for _, col := range []string{
		"ADD COLUMN stripe_customer_id ", "ADD COLUMN stripe_payment_method_id ",
		"ADD COLUMN noshow_fee_cents ", "ADD COLUMN fee_agreed_at ",
	} {
		if !strings.Contains(text, "ALTER TABLE sbk_bookings "+col) {
			t.Errorf("004 lacks %q", col)
		}
	}
	if strings.Contains(text, "DROP ") {
		t.Error("004 must only append")
	}
}

// TestVoucherTables: 005 only appends; the voucher tables, the named
// constraints and the four ALTER TABLE statements exist.
func TestVoucherTables(t *testing.T) {
	raw, err := os.ReadFile("migrations/005_vouchers.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, tbl := range []string{"sbk_vouchers", "sbk_voucher_ledger", "sbk_voucher_fails"} {
		if !strings.Contains(text, "CREATE TABLE "+tbl+" (") {
			t.Errorf("005 does not create %s", tbl)
		}
	}
	for _, name := range []string{
		"sbk_vouchers_code_key", "sbk_vouchers_secret_key", "sbk_vouchers_form_token_key",
		"sbk_vouchers_balance_nonneg", "sbk_voucher_ledger_reason", "sbk_voucher_ledger_refund_once",
		"sbk_bookings_voucher_cents", "sbk_payments_voucher_fk",
	} {
		if !strings.Contains(text, name+" ") {
			t.Errorf("no %s in 005", name)
		}
	}
	for _, alter := range []string{
		"ALTER TABLE sbk_bookings ADD COLUMN voucher_id ",
		"ALTER TABLE sbk_bookings ADD COLUMN voucher_cents ",
		"ALTER TABLE sbk_audit ADD COLUMN voucher_id ",
		"ALTER TABLE sbk_payments ADD CONSTRAINT sbk_payments_voucher_fk ",
	} {
		if !strings.Contains(text, alter) {
			t.Errorf("005 lacks %q", alter)
		}
	}
	if strings.Contains(text, "DROP ") {
		t.Error("005 must only append")
	}
}

// TestDeskTables: 006 only appends; the notes table, its cascade and the
// retention indexes exist.
func TestDeskTables(t *testing.T) {
	raw, err := os.ReadFile("migrations/006_desk.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	block := tableBlock(t, text, "sbk_client_notes")
	for _, col := range []string{"id bigserial", "client_id bigint NOT NULL", "body_sealed text NOT NULL", "by_role text NOT NULL", "created_at timestamptz NOT NULL"} {
		if !strings.Contains(block, col) {
			t.Errorf("sbk_client_notes lacks %q", col)
		}
	}
	if !strings.Contains(block, "ON DELETE CASCADE") {
		t.Error("sbk_client_notes must go with its client (ON DELETE CASCADE)")
	}
	for _, idx := range []string{"sbk_client_notes_client_idx", "sbk_test_records_created_idx", "sbk_clients_last_seen_idx"} {
		if !strings.Contains(text, "CREATE INDEX "+idx+" ") {
			t.Errorf("006 lacks index %s", idx)
		}
	}
	if strings.Contains(text, "DROP ") || strings.Contains(text, "ALTER TABLE") {
		t.Error("006 must only add")
	}
}

// TestVisitTables: 007 only alters and indexes; every visit column exists.
func TestVisitTables(t *testing.T) {
	raw, err := os.ReadFile("migrations/007_visits.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, bad := range []string{"CREATE TABLE", "CREATE FUNCTION", "CREATE TRIGGER", "DROP "} {
		if strings.Contains(text, bad) {
			t.Errorf("007 must only alter and index, found %q", bad)
		}
	}
	for _, col := range []string{
		"ADD COLUMN location text", "ADD COLUMN arrival_windows jsonb", "ADD COLUMN travel_minutes int",
		"ADD COLUMN visit jsonb", "ADD COLUMN address text", "ADD COLUMN postcode text", "ADD COLUMN access_notes text",
		"ADD COLUMN window_starts_at timestamptz", "ADD COLUMN window_ends_at timestamptz",
		"ADD COLUMN after_visit_queued_at timestamptz", "CREATE INDEX sbk_bookings_after_visit_idx ",
	} {
		if !strings.Contains(text, col) {
			t.Errorf("007 lacks %q", col)
		}
	}
}

// TestModeTables: 008 only alters; every mode column exists with its check
// and nothing else is added.
func TestModeTables(t *testing.T) {
	raw, err := os.ReadFile("migrations/008_mode.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, bad := range []string{"CREATE ", "DROP ", "FUNCTION", "TRIGGER"} {
		if strings.Contains(text, bad) {
			t.Errorf("008 must only alter, found %q", bad)
		}
	}
	for _, col := range []string{
		"ADD COLUMN mode text NOT NULL DEFAULT 'in_person'", "CHECK (mode IN ('in_person', 'video', 'either'))",
		"ADD COLUMN intake_form text NOT NULL DEFAULT ''", "ADD COLUMN requires_mode text NOT NULL DEFAULT 'offer'",
		"CHECK (requires_mode IN ('offer', 'only_after'))", "ALTER TABLE sbk_staff ADD COLUMN video_link text;",
		"CHECK (mode IN ('in_person', 'video'))", "ALTER TABLE sbk_clients ADD COLUMN birth_date text;",
	} {
		if !strings.Contains(text, col) {
			t.Errorf("008 lacks %q", col)
		}
	}
	if n := strings.Count(text, "ADD COLUMN"); n != 6 {
		t.Errorf("008 adds %d columns, want the 6 of section 28", n)
	}
}

// TestRaceConstraintsNamed: isLostRace recognises a lost race by constraint
// name, so each name must exist in the schema.
func TestRaceConstraintsNamed(t *testing.T) {
	text := migrationText(t)
	for _, name := range []string{
		"sbk_cells_owner_cell", "sbk_bookings_all_cells", "sbk_blocks_all_cells", "sbk_time_off_all_cells",
		"sbk_holds_all_cells", "sbk_holds_token_hash_key", "sbk_bookings_ref_key",
	} {
		if !strings.Contains(text, "CONSTRAINT "+name+" ") {
			t.Errorf("no CONSTRAINT %s in the migrations", name)
		}
	}
}
