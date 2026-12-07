package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readImportMigration(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("migrations/004_import_insights.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestImportMigrationShape(t *testing.T) {
	sql := readImportMigration(t)
	if !strings.HasPrefix(sql, "-- +goose Up") || strings.Contains(sql, "-- +goose Down") {
		t.Fatal("migration needs exactly an Up section, first")
	}
	if bad := regexp.MustCompile(`(?i)\b(create\s+(or\s+replace\s+)?(function|trigger|extension|policy|schema)|grant|public)\b|pg_`).FindString(sql); bad != "" {
		t.Fatalf("migration contains %q", bad)
	}
	flat := regexp.MustCompile(`\s+`).ReplaceAllString(sql, " ")
	tables := []string{"snapshots", "import_runs", "import_rows"}
	for _, table := range tables {
		if !strings.Contains(flat, "CREATE TABLE "+table+" (") {
			t.Errorf("migration lacks table %s", table)
		}
	}
	if n := strings.Count(sql, "CREATE TABLE"); n != len(tables) {
		t.Errorf("%d tables, want %d", n, len(tables))
	}
	for _, want := range []string{"PRIMARY KEY (run_id, chunk, line)", "members_created_idx", "import_rows_email_idx"} {
		if !strings.Contains(flat, want) {
			t.Errorf("migration lacks %s", want)
		}
	}
	if strings.Contains(strings.ToUpper(sql), "ADD COLUMN") {
		t.Error("migration must not add a column to an existing table")
	}
}

// TestImportMigrationCascades: staged rows go with their run.
func TestImportMigrationCascades(t *testing.T) {
	sql := readImportMigration(t)
	refs := regexp.MustCompile(`REFERENCES \w+\(\w+\)[^,\n]*`).FindAllString(sql, -1)
	if len(refs) != 1 {
		t.Fatalf("%d foreign keys, want 1", len(refs))
	}
	if !strings.Contains(refs[0], "import_runs(id) ON DELETE CASCADE") {
		t.Errorf("foreign key is %q", refs[0])
	}
}

// TestImportMigrationNoRawLine: the uploaded file is never kept line by line.
func TestImportMigrationNoRawLine(t *testing.T) {
	sql := readImportMigration(t)
	if m := regexp.MustCompile(`(?im)^\s*(raw|line_text|source_line)\w*\s`).FindString(sql); m != "" {
		t.Fatalf("a column may hold the raw file line: %q", m)
	}
}
