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
	text := migrationText(t)
	i := strings.Index(text, "-- +goose Down")
	if !strings.HasPrefix(text, "-- +goose Up") || i < 0 {
		t.Fatal("001_setup.sql needs a goose Up and a goose Down section")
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
