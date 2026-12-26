package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestPodcastFeedsMigrationShape pins migration 016: an Up section only, no
// functions or triggers, two tables whose foreign keys cascade, one live
// token per member and a unique token hash.
func TestPodcastFeedsMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/016_podcast_feeds.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if !strings.HasPrefix(sql, "-- +goose Up") || strings.Contains(sql, "-- +goose Down") {
		t.Fatal("migration needs exactly an Up section, first")
	}
	if bad := regexp.MustCompile(`(?i)\b(create\s+(or\s+replace\s+)?(function|trigger|extension|policy|schema)|grant|public)\b|pg_|\$\$`).FindString(sql); bad != "" {
		t.Fatalf("migration contains %q", bad)
	}
	if n := strings.Count(sql, "CREATE TABLE"); n != 2 {
		t.Errorf("%d tables, want 2", n)
	}
	refs := regexp.MustCompile(`REFERENCES \w+\(\w+\)[^,]*`).FindAllString(sql, -1)
	if len(refs) != 2 {
		t.Fatalf("%d foreign keys, want 2", len(refs))
	}
	for _, r := range refs {
		if !strings.Contains(r, "ON DELETE CASCADE") {
			t.Errorf("foreign key without cascade: %q", r)
		}
	}
	flat := regexp.MustCompile(`\s+`).ReplaceAllString(sql, " ")
	for _, want := range []string{
		"CREATE UNIQUE INDEX podcast_tokens_live ON podcast_tokens (member_id) WHERE revoked_at IS NULL",
		"token_hash text NOT NULL UNIQUE CHECK (length(token_hash) = 64)",
		"CREATE INDEX podcast_tokens_member ON podcast_tokens (member_id);",
		"PRIMARY KEY (token_id, day, app)",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("migration lacks %q", want)
		}
	}
}
