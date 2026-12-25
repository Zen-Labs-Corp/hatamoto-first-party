package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestDirectoryMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/012_directory.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if !strings.HasPrefix(sql, "-- +goose Up") || strings.Contains(sql, "-- +goose Down") {
		t.Fatal("migration needs exactly an Up section, first")
	}
	if bad := regexp.MustCompile(`(?i)\b(function|trigger|extension|policy|schema|grant|public|copy)\b|pg_|\$\$`).FindString(sql); bad != "" {
		t.Fatalf("migration contains %q", bad)
	}
	for _, want := range []string{
		"CREATE TABLE listings (",
		"CREATE TABLE listing_values (",
		"CREATE TABLE listing_consents (",
		"member_id bigint PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE",
		"state IN ('pending','listed','hidden','declined')",
		"slug text UNIQUE",
		"CREATE INDEX listings_state_name_idx ON listings (state, lower(name));",
		"CREATE INDEX listing_values_member_idx ON listing_values (member_id);",
		"CREATE INDEX listing_values_key_value_idx ON listing_values (field_key, value);",
		"CREATE INDEX listing_consents_member_idx ON listing_consents (member_id);",
		"withdrawn_at timestamptz",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q", want)
		}
	}
	if n := strings.Count(sql, "member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE"); n != 2 {
		t.Errorf("%d cascading member references on the value and consent tables, want 2", n)
	}
	// Every statement carries a comment line above it.
	lines := strings.Split(strings.TrimSpace(sql), "\n")
	for i, l := range lines {
		if (strings.HasPrefix(l, "CREATE TABLE") || strings.HasPrefix(l, "CREATE INDEX")) && !strings.HasPrefix(lines[i-1], "--") && !strings.HasSuffix(lines[i-1], ",") && !strings.HasPrefix(lines[i-1], ");") {
			t.Errorf("no comment above %q", l)
		}
	}
	slug := regexp.MustCompile(`slug ~ '(\^[^']+\$)'`).FindStringSubmatch(sql)
	if slug == nil {
		t.Fatal("no slug check")
	}
	re := regexp.MustCompile(slug[1])
	for _, ok := range []string{"a", "timber-co", "a1-b2"} {
		if !re.MatchString(ok) {
			t.Errorf("slug %q rejected", ok)
		}
	}
	for _, bad := range []string{"", "-a", "a-", "a--b", "A", strings.Repeat("a", 81)} {
		if re.MatchString(bad) {
			t.Errorf("slug %q accepted", bad)
		}
	}
}
