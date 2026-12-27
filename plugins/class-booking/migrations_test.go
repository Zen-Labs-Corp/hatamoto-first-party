package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

func readMigration(t *testing.T) string {
	t.Helper()
	return readFile(t, "migrations/001_core.sql")
}

func TestMigrationsFiles(t *testing.T) {
	files, err := filepath.Glob("migrations/*")
	if err != nil || !slices.Equal(files, []string{"migrations/001_core.sql", "migrations/002_schedule.sql", "migrations/003_book.sql", "migrations/004_pay.sql", "migrations/005_desk.sql", "migrations/006_desk_product.sql", "migrations/007_site_signin.sql", "migrations/008_attendees.sql", "migrations/009_register.sql", "migrations/010_days.sql", "migrations/011_hourly.sql", "migrations/012_allowances.sql"}) {
		t.Fatalf("migrations/ holds %v, want 001_core.sql, 002_schedule.sql, 003_book.sql, 004_pay.sql, 005_desk.sql, 006_desk_product.sql 007_site_signin.sql, 008_attendees.sql, 009_register.sql 010_days.sql, 011_hourly.sql and 012_allowances.sql", files)
	}
	text := strings.ToLower(readFile(t, "migrations/002_schedule.sql"))
	if strings.Contains(text, "-- +goose down") || strings.Contains(text, "create table") {
		t.Error("002_schedule.sql has a Down section or creates a table")
	}
	for _, m := range regexp.MustCompile(`create (unique )?index[^\n(]*`).FindAllString(text, -1) {
		if !strings.Contains(m, "if not exists") {
			t.Errorf("not idempotent: %q", m)
		}
	}
}

func TestMigrationsIdempotentDDL(t *testing.T) {
	text := readMigration(t)
	if strings.Contains(strings.ToLower(text), "-- +goose down") {
		t.Error("001_core.sql has a Down section")
	}
	for _, m := range regexp.MustCompile(`(?i)create (unique )?(table|index)[^\n(]*`).FindAllString(text, -1) {
		if !strings.Contains(strings.ToLower(m), "if not exists") {
			t.Errorf("not idempotent: %q", m)
		}
	}
}

func TestMigrationTables(t *testing.T) {
	text := readMigration(t)
	for _, tbl := range tables {
		if !strings.Contains(text, "CREATE TABLE IF NOT EXISTS "+tbl+" (") {
			t.Errorf("001_core.sql does not create %s", tbl)
		}
	}
	if n := strings.Count(strings.ToLower(text), "create table"); n != len(tables) {
		t.Errorf("%d tables created, want %d", n, len(tables))
	}
}

// TestNamedConstraints: every CHECK, UNIQUE and REFERENCES carries a name that
// starts with cb_, so a failed write is mapped by its constraint name.
func TestNamedConstraints(t *testing.T) {
	text := sqlLineComment.ReplaceAllString(readMigration(t), "")
	named := regexp.MustCompile(`CONSTRAINT cb_\w+ $`)
	for _, m := range regexp.MustCompile(`\b(CHECK|UNIQUE|REFERENCES|FOREIGN KEY)\b`).FindAllStringIndex(text, -1) {
		before := text[:m[0]]
		if strings.HasSuffix(before, "CREATE ") {
			continue // CREATE UNIQUE INDEX
		}
		if !named.MatchString(before) {
			t.Errorf("unnamed constraint near %.60q", text[m[0]:])
		}
	}
}

func TestContractColumns(t *testing.T) {
	text := readMigration(t)
	for _, want := range []string{"first_class", "applies_to", "'drop-in'", "kind IN ('session')"} {
		if !strings.Contains(text, want) {
			t.Errorf("001_core.sql lacks %q", want)
		}
	}
	if strings.Contains(text, "dropin") || strings.Contains(text, "applies_value") {
		t.Error("001_core.sql uses a name the contract does not")
	}
}
