package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readMigration(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestMigrationShape(t *testing.T) {
	sql := readMigration(t)
	if !strings.HasPrefix(sql, "-- +goose Up") || strings.Contains(sql, "-- +goose Down") {
		t.Fatal("migration needs exactly an Up section, first")
	}
	if bad := regexp.MustCompile(`(?i)\b(create\s+(or\s+replace\s+)?(function|trigger|extension|policy|schema)|grant|public)\b|pg_`).FindString(sql); bad != "" {
		t.Fatalf("migration contains %q", bad)
	}
	flat := regexp.MustCompile(`\s+`).ReplaceAllString(sql, " ")
	for _, table := range []string{"members", "consents", "sign_in_tokens", "sessions", "segments", "member_segments", "saved", "events", "rate_counters"} {
		if !strings.Contains(flat, "CREATE TABLE "+table+" (") {
			t.Errorf("migration lacks table %s", table)
		}
	}
	if n := strings.Count(sql, "CREATE TABLE"); n != 9 {
		t.Errorf("%d tables, want 9", n)
	}
	for _, want := range []string{"token_hash text PRIMARY KEY CHECK (length(token_hash) = 64)", "id_hash text PRIMARY KEY CHECK (length(id_hash) = 64)"} {
		if !strings.Contains(flat, want) {
			t.Errorf("migration lacks %q", want)
		}
	}
}

// TestMigrationCascades: every foreign key of a child table deletes with its
// parent, so erasing a member erases everything about them.
func TestMigrationCascades(t *testing.T) {
	sql := readMigration(t)
	refs := regexp.MustCompile(`REFERENCES \w+\(\w+\)[^,]*`).FindAllString(sql, -1)
	if len(refs) != 7 {
		t.Fatalf("%d foreign keys, want 7", len(refs))
	}
	for _, r := range refs {
		if !strings.Contains(r, "ON DELETE CASCADE") {
			t.Errorf("foreign key without cascade: %q", r)
		}
	}
}

func TestMigrationPaid(t *testing.T) {
	raw, err := os.ReadFile("migrations/002_paid.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if !strings.HasPrefix(sql, "-- +goose Up") || strings.Contains(sql, "-- +goose Down") {
		t.Fatal("migration needs exactly an Up section, first")
	}
	if bad := regexp.MustCompile(`(?i)\b(create\s+(or\s+replace\s+)?(function|trigger|extension|policy|schema)|grant|public)\b|pg_`).FindString(sql); bad != "" {
		t.Fatalf("migration contains %q", bad)
	}
	if n := strings.Count(sql, "CREATE TABLE"); n != 3 {
		t.Errorf("%d tables, want 3", n)
	}
	for _, table := range []string{"tiers", "stripe_events", "pending_claims"} {
		if !strings.Contains(sql, "CREATE TABLE "+table+" (") {
			t.Errorf("migration lacks table %s", table)
		}
	}
	if !strings.Contains(sql, `'^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$'`) {
		t.Error("migration lacks the core tier slug rule")
	}
	if strings.Contains(sql, "comp_until") {
		t.Error("comp_until belongs to 001")
	}
	for _, line := range strings.Split(sql, "\n") {
		if regexp.MustCompile(`(?i)^\s+(add column\s+)?\w*card\w*\s`).MatchString(line) {
			t.Errorf("card column in %q", line)
		}
	}
}
