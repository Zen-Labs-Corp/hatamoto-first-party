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

func TestInventoryInvariants(t *testing.T) {
	raw, err := os.ReadFile("migrations/001_inventory.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"UNIQUE (unit_id, night)", "stay_holds_all_nights", "stay_holds_code_key", "stay_nights_unit_night"} {
		if !strings.Contains(text, want) {
			t.Errorf("001_inventory.sql lacks %q", want)
		}
	}
	// The inventory migrations know nothing of bookings; the booking flow's own
	// migrations (003 on) create them.
	for _, f := range []string{"migrations/001_inventory.sql", "migrations/002_rates.sql"} {
		if strings.Contains(readFile(t, f), "stay_bookings") {
			t.Errorf("%s mentions stay_bookings, which belongs to the booking flow", f)
		}
	}
}

func TestRatesTables(t *testing.T) {
	text := migrationText(t)
	for _, tbl := range []string{
		"stay_room_types", "stay_units", "stay_closed_dates", "stay_holds", "stay_nights",
		"stay_rate_plans", "stay_seasons", "stay_prices", "stay_restrictions", "stay_fees",
	} {
		if !strings.Contains(text, "CREATE TABLE "+tbl+" (") {
			t.Errorf("no migration creates %s", tbl)
		}
	}
	raw, err := os.ReadFile("migrations/002_rates.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Same pattern as the offer rate_code of the room schema: an offer code
	// with an underscore must be able to match a plan.
	if !strings.Contains(string(raw), "^[a-z0-9_-]{1,40}$") {
		t.Error("002_rates.sql: rate plan code pattern differs from the offer rate_code pattern")
	}
}
