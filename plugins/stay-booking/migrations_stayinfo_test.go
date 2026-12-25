package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestStayInfoMigrationShape pins 008: one table with the eight contract
// columns, no function or trigger, and no later migration.
func TestStayInfoMigrationShape(t *testing.T) {
	const file = "migrations/008_stay_info.sql"
	if got := strings.Join(createdTables(t, file), " "); got != "stay_info" {
		t.Errorf("008 creates %q, want stay_info", got)
	}
	text := sqlLineComment.ReplaceAllString(readFile(t, file), "")
	for _, s := range []string{
		"room_type_id text PRIMARY KEY REFERENCES stay_room_types (id)", "address text NOT NULL DEFAULT ''",
		"arrival_window text NOT NULL DEFAULT ''", "directions text NOT NULL DEFAULT ''",
		"access_code_sealed text CHECK", "wifi_name text NOT NULL DEFAULT ''",
		"wifi_password_sealed text CHECK", "updated_at timestamptz NOT NULL DEFAULT now()",
	} {
		if !strings.Contains(text, s) {
			t.Errorf("008 lacks %s", s)
		}
	}
	for _, s := range []string{"CREATE FUNCTION", "CREATE TRIGGER"} {
		if strings.Contains(strings.ToUpper(text), s) {
			t.Errorf("008 must not contain %s", s)
		}
	}
	if more, _ := filepath.Glob("migrations/009*"); len(more) != 0 {
		t.Errorf("unexpected migrations %v", more)
	}
}
