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

// migrationParts splits 001_setup.sql into its Up and Down text.
func migrationParts(t *testing.T) (up, down string) {
	t.Helper()
	return partsOf(t, "migrations/001_setup.sql")
}

// partsOf splits one migration file into its Up and Down text.
func partsOf(t *testing.T, file string) (up, down string) {
	t.Helper()
	text := readFile(t, file)
	i := strings.Index(text, "-- +goose Down")
	if !strings.HasPrefix(text, "-- +goose Up") || i < 0 {
		t.Fatal(file + " needs a goose Up and a goose Down section")
	}
	return text[:i], text[i:]
}

var setupTables = []string{"tb_services", "tb_areas", "tb_tables", "tb_combos", "tb_combo_tables", "tb_closures"}

func TestSetupTables(t *testing.T) {
	up, down := migrationParts(t)
	for _, tbl := range setupTables {
		if !strings.Contains(up, "CREATE TABLE "+tbl+" (") {
			t.Errorf("Up does not create %s", tbl)
		}
		if !strings.Contains(down, "DROP TABLE "+tbl+";") {
			t.Errorf("Down does not drop %s", tbl)
		}
	}
	// A table is dropped before the tables it references.
	for _, pair := range [][2]string{
		{"tb_closures", "tb_services"}, {"tb_combo_tables", "tb_combos"},
		{"tb_combo_tables", "tb_tables"}, {"tb_tables", "tb_areas"},
	} {
		if strings.Index(down, "DROP TABLE "+pair[0]+";") > strings.Index(down, "DROP TABLE "+pair[1]+";") {
			t.Errorf("Down drops %s after %s", pair[0], pair[1])
		}
	}
}

// TestSetupConstraintNames pins the names the Go code matches in database
// errors.
func TestSetupConstraintNames(t *testing.T) {
	up, _ := migrationParts(t)
	for _, name := range []string{
		"tb_services_name_key", "tb_areas_name_key", "tb_areas_code_key", "tb_tables_label_key",
		"tb_tables_area_fk", "tb_combo_tables_combo_fk", "tb_combo_tables_table_fk", "tb_closures_service_fk",
	} {
		if !strings.Contains(up, name) {
			t.Errorf("Up lacks the constraint %s", name)
		}
	}
	if n := strings.Count(up, "ON DELETE CASCADE"); n != 1 || !strings.Contains(up, "tb_combo_tables_combo_fk REFERENCES tb_combos (id) ON DELETE CASCADE") {
		t.Errorf("ON DELETE CASCADE appears %d times, want once on tb_combo_tables_combo_fk", n)
	}
}

func TestMigrationNoSchemaName(t *testing.T) {
	text := migrationText(t)
	if strings.Contains(text, "plugin_table_booking") || strings.Contains(text, "$$") {
		t.Error("migration names the schema or uses $$")
	}
	for _, lit := range sqlLiteral.FindAllString(sqlLineComment.ReplaceAllString(text, ""), -1) {
		if strings.Contains(lit, ";") {
			t.Errorf("literal %s holds a semicolon", lit)
		}
	}
}

var engineTables = []string{"tb_meta", "tb_guests", "tb_holds", "tb_bookings", "tb_table_claims", "tb_slot_counts", "tb_mail_queue"}

// TestEngineTables: Up creates and Down drops the engine tables and the
// reference sequence, in reverse order.
func TestEngineTables(t *testing.T) {
	up, down := partsOf(t, "migrations/002_engine.sql")
	for _, tbl := range engineTables {
		if !strings.Contains(up, "CREATE TABLE "+tbl+" (") {
			t.Errorf("Up does not create %s", tbl)
		}
		if !strings.Contains(down, "DROP TABLE "+tbl+";") {
			t.Errorf("Down does not drop %s", tbl)
		}
	}
	if !strings.Contains(up, "CREATE SEQUENCE tb_booking_ref_seq START 1000;") || !strings.Contains(down, "DROP SEQUENCE tb_booking_ref_seq;") {
		t.Error("the booking reference sequence is not created and dropped")
	}
	if !strings.Contains(down, "ALTER TABLE tb_services DROP COLUMN confirm_text;") {
		t.Error("Down keeps tb_services.confirm_text")
	}
	last := -1
	for i := len(engineTables) - 1; i >= 0; i-- {
		at := strings.Index(down, "DROP TABLE "+engineTables[i]+";")
		if at < last {
			t.Errorf("Down drops %s out of reverse order", engineTables[i])
		}
		last = at
	}
}

// TestEngineConstraintNames pins the names the Go code matches in database
// errors and the ones the tests rely on.
func TestEngineConstraintNames(t *testing.T) {
	up, _ := partsOf(t, "migrations/002_engine.sql")
	for _, name := range []string{
		"tb_holds_taken_chk", "tb_bookings_taken_chk", "tb_table_claims_pkey", "tb_slot_counts_pkey",
		"tb_bookings_manage_key", "tb_bookings_ics_key", "tb_guests_email_key", "tb_mail_queue_kind_chk",
		"tb_services_confirm_chk", "tb_slot_counts_nonneg_chk", "tb_bookings_ref_key",
	} {
		if !strings.Contains(up, name) {
			t.Errorf("Up lacks the constraint %s", name)
		}
	}
}

// TestEngineMigrationWords: the engine tables are shared with other kits, so
// no word of one business type may appear, comments included.
func TestEngineMigrationWords(t *testing.T) {
	raw := readFile(t, "migrations/002_engine.sql")
	if m := regexp.MustCompile(`(?i)restaurants?|diners?|dish(es)?|reservation_tables?`).FindString(raw); m != "" {
		t.Errorf("002_engine.sql holds the word %q", m)
	}
}
