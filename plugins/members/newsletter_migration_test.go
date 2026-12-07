package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readNewsletterMigration(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("migrations/003_newsletter.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestNewsletterMigrationShape(t *testing.T) {
	sql := readNewsletterMigration(t)
	if !strings.HasPrefix(sql, "-- +goose Up") || strings.Contains(sql, "-- +goose Down") {
		t.Fatal("migration needs exactly an Up section, first")
	}
	if bad := regexp.MustCompile(`(?i)\b(create\s+(or\s+replace\s+)?(function|trigger|extension|policy|schema)|grant|public)\b|pg_`).FindString(sql); bad != "" {
		t.Fatalf("migration contains %q", bad)
	}
	if bad := regexp.MustCompile(`(?i)\b(tiers|plan_\w*)\b`).FindString(sql); bad != "" {
		t.Fatalf("migration references a later migration's object %q", bad)
	}
	flat := regexp.MustCompile(`\s+`).ReplaceAllString(sql, " ")
	tables := []string{"newsletter_meta", "issues", "issue_links", "sends", "suppressions", "webhook_events", "welcomes", "email_segments"}
	for _, table := range tables {
		if !strings.Contains(flat, "CREATE TABLE "+table+" (") {
			t.Errorf("migration lacks table %s", table)
		}
	}
	if n := strings.Count(sql, "CREATE TABLE"); n != len(tables) {
		t.Errorf("%d tables, want %d", n, len(tables))
	}
	if !strings.Contains(flat, "UNIQUE (issue_id, member_id)") {
		t.Error("sends lacks UNIQUE (issue_id, member_id)")
	}
}

func TestNewsletterMigrationNoAddress(t *testing.T) {
	sql := readNewsletterMigration(t)
	if m := regexp.MustCompile(`(?im)^\s*(email|address|addr)\w*\s`).FindString(sql); m != "" {
		t.Fatalf("a column may hold an address: %q", m)
	}
}

// TestNewsletterMigrationCascades: every foreign key deletes with its parent,
// so pruning or erasing a member erases their sends and welcome.
func TestNewsletterMigrationCascades(t *testing.T) {
	sql := readNewsletterMigration(t)
	refs := regexp.MustCompile(`REFERENCES \w+\(\w+\)[^,\n]*`).FindAllString(sql, -1)
	if len(refs) != 4 {
		t.Fatalf("%d foreign keys, want 4", len(refs))
	}
	for _, r := range refs {
		if !strings.Contains(r, "ON DELETE CASCADE") {
			t.Errorf("foreign key without cascade: %q", r)
		}
	}
}
