package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// migrationGuardWords are refused by core's SQL guard anywhere in a statement.
var migrationGuardWords = map[string]bool{
	"public": true, "set_config": true, "current_setting": true, "copy": true,
	"information_schema": true, "session_user": true,
	"temp": true, "policy": true, "grant": true,
}

var migrationWord = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

func TestMigrationFiles(t *testing.T) {
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "001_requests.sql" {
		t.Fatalf("migrations = %v, want only 001_requests.sql", files)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for _, want := range []string{"-- +goose Up", "CONSTRAINT requests_submission_key UNIQUE (form_id, submission_id)"} {
		if !strings.Contains(sql, want) {
			t.Errorf("migration lacks %q", want)
		}
	}
	for _, w := range migrationWord.FindAllString(strings.ToLower(sql), -1) {
		if migrationGuardWords[w] || strings.HasPrefix(w, "pg_") || strings.HasPrefix(w, "dblink") {
			t.Errorf("migration holds the refused word %q", w)
		}
	}
	upper := strings.ToUpper(sql)
	for _, bad := range []string{"CREATE FUNCTION", "CREATE TRIGGER", "CREATE EXTENSION", "CREATE SCHEMA", "-- +GOOSE DOWN"} {
		if strings.Contains(upper, bad) {
			t.Errorf("migration holds %q", bad)
		}
	}
}
