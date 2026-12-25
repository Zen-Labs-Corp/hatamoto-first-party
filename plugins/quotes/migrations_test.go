package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	sort.Strings(files)
	if len(files) != 6 || filepath.Base(files[0]) != "001_requests.sql" || filepath.Base(files[1]) != "002_quotes.sql" ||
		filepath.Base(files[2]) != "003_acceptance.sql" || filepath.Base(files[3]) != "004_aftercare.sql" ||
		filepath.Base(files[4]) != "005_dates.sql" ||
		filepath.Base(files[5]) != "006_templates.sql" {
		t.Fatalf("migrations = %v, want 001_requests.sql, 002_quotes.sql, 003_acceptance.sql, 004_aftercare.sql, 005_dates.sql and 006_templates.sql", files)
	}
	for _, f := range files {
		checkMigration(t, f)
	}
}

func checkMigration(t *testing.T, file string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	wants := map[string][]string{
		"001_requests.sql": {"-- +goose Up", "CONSTRAINT requests_submission_key UNIQUE (form_id, submission_id)"},
		"002_quotes.sql":   {"-- +goose Up", "UNIQUE (quote_id, version)", "START WITH 1001", "WHERE sent_at IS NULL"},
		"003_acceptance.sql": {"-- +goose Up", "event_id text PRIMARY KEY", "UNIQUE (quote_id, version)", "UNIQUE (session_id)",
			"UNIQUE (acceptance_id, attempt)", "UNIQUE (quote_id, version, kind, day)"},
		"004_aftercare.sql": {"-- +goose Up", "request_id bigint PRIMARY KEY REFERENCES requests (id) ON DELETE CASCADE",
			"optout_hash text NOT NULL UNIQUE", "ADD COLUMN opted_out_at timestamptz"},
		"005_dates.sql": {"-- +goose Up", "CREATE UNIQUE INDEX dates_resource_date ON dates (resource, date)",
			`"from" date NOT NULL`, `"to" date NOT NULL`, "ADD COLUMN lost_date_at timestamptz"},
		"006_templates.sql": {"-- +goose Up", "UNIQUE (template_id, position)",
			"quote_id bigint PRIMARY KEY REFERENCES quotes (id) ON DELETE CASCADE", "ADD COLUMN asked_date date"},
	}[filepath.Base(file)]
	for _, want := range wants {
		if !strings.Contains(sql, want) {
			t.Errorf("%s lacks %q", file, want)
		}
	}
	for _, w := range migrationWord.FindAllString(strings.ToLower(sql), -1) {
		if migrationGuardWords[w] || strings.HasPrefix(w, "pg_") || strings.HasPrefix(w, "dblink") {
			t.Errorf("%s holds the refused word %q", file, w)
		}
	}
	upper := strings.ToUpper(sql)
	for _, bad := range []string{"CREATE FUNCTION", "CREATE TRIGGER", "CREATE EXTENSION", "CREATE SCHEMA", "-- +GOOSE DOWN"} {
		if strings.Contains(upper, bad) {
			t.Errorf("%s holds %q", file, bad)
		}
	}
}
