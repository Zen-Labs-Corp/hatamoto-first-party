package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPodcastMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/015_podcast.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if !strings.HasPrefix(sql, "-- +goose Up") || strings.Contains(sql, "-- +goose Down") {
		t.Fatal("migration needs exactly an Up section, first")
	}
	if bad := regexp.MustCompile(`(?i)\\b(create\\s+(or\\s+replace\\s+)?(function|trigger|extension|policy|schema)|grant|public)\\b|pg_|\\$\\$`).FindString(sql); bad != "" {
		t.Fatalf("migration contains %q", bad)
	}
	if n := strings.Count(sql, "CREATE TABLE"); n != 3 {
		t.Errorf("%d tables, want 3", n)
	}
	for _, want := range []string{
		"INSERT INTO podcast_show (id) VALUES (1)",
		"content_type text NOT NULL DEFAULT 'episode'",
		"funding_url text NOT NULL DEFAULT '/subscribe'",
		"locked boolean NOT NULL DEFAULT true",
		"podcast_guid text", "new_feed_url text", "owner_email text", "artwork_url text",
		"feed_gen bigint", "build_seq bigint", "reconcile_cursor text", "reconcile_started_at timestamptz",
		"entity_id text PRIMARY KEY", "access_level text", "access_tiers jsonb", "fmt int", "xml text", "esc_len int", "problems jsonb",
		"PRIMARY KEY (gen, part)", "etag text",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("migration lacks %q", want)
		}
	}
}
