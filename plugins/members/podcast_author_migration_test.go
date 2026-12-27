package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPodcastAuthorMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/019_podcast_author_field.sql")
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
	for _, want := range []string{
		"ALTER TABLE podcast_show ADD COLUMN author_field text NOT NULL DEFAULT ''",
		"author_field ~ '^[a-z][a-z0-9_-]{0,63}$'",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("migration lacks %q", want)
		}
	}
}
