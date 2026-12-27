package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestMigrationFiles(t *testing.T) {
	files, err := filepath.Glob("migrations/*")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"migrations/001_core.sql", "migrations/002_results.sql", "migrations/003_club_fixes.sql"}; !slices.Equal(files, want) {
		t.Fatalf("migrations %v, want %v", files, want)
	}
}

func TestCoreMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/001_core.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if !strings.HasPrefix(sql, "-- +goose Up") {
		t.Fatal("migration does not start with -- +goose Up")
	}
	if strings.Contains(sql, "+goose Down") {
		t.Fatal("migration has a Down section")
	}
	var body []string
	for _, line := range strings.Split(sql, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			body = append(body, line)
		}
	}
	code := strings.Join(body, "\n")
	var tables []string
	for _, m := range regexp.MustCompile(`(?i)CREATE TABLE\s+([a-z_]+)\s*\(`).FindAllStringSubmatch(code, -1) {
		tables = append(tables, m[1])
	}
	slices.Sort(tables)
	want := []string{"fx_competitions", "fx_deductions", "fx_divisions", "fx_jobs", "fx_matches", "fx_results", "fx_seasons", "fx_sides"}
	if !slices.Equal(tables, want) {
		t.Fatalf("tables %v, want %v", tables, want)
	}
	if m := regexp.MustCompile(`(?i)\b(function|trigger|grant|extension|policy|schema|public|copy)\b|pg_`).FindString(code); m != "" {
		t.Fatalf("migration uses banned word %q", m)
	}
}

func TestClubFixesMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/003_club_fixes.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if !strings.HasPrefix(sql, "-- +goose Up") {
		t.Fatal("migration does not start with -- +goose Up")
	}
	if strings.Contains(sql, "+goose Down") {
		t.Fatal("migration has a Down section")
	}
	var body []string
	for _, line := range strings.Split(sql, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			body = append(body, line)
		}
	}
	code := strings.Join(body, "\n")
	var tables []string
	for _, m := range regexp.MustCompile(`(?i)CREATE TABLE\s+([a-z_]+)\s*\(`).FindAllStringSubmatch(code, -1) {
		tables = append(tables, m[1])
	}
	slices.Sort(tables)
	if want := []string{"fx_cache_gen", "fx_secrets", "fx_standings_cache"}; !slices.Equal(tables, want) {
		t.Fatalf("tables %v, want %v", tables, want)
	}
	var indexes []string
	for _, m := range regexp.MustCompile(`(?i)CREATE INDEX\s+([a-z_]+)\s+ON\s+fx_matches\b`).FindAllStringSubmatch(code, -1) {
		indexes = append(indexes, m[1])
	}
	want := []string{"fx_matches_division", "fx_matches_home_side", "fx_matches_away_side", "fx_matches_result"}
	if !slices.Equal(indexes, want) {
		t.Fatalf("indexes %v, want %v", indexes, want)
	}
	if !regexp.MustCompile(`(?i)ALTER TABLE\s+fx_result_tokens\s+ADD COLUMN\s+off_at\b`).MatchString(code) {
		t.Fatal("migration does not add fx_result_tokens.off_at")
	}
	if m := regexp.MustCompile(`(?i)\b(function|trigger|concurrently|grant|extension|policy|schema|public|copy)\b|pg_`).FindString(code); m != "" {
		t.Fatalf("migration uses banned word %q", m)
	}
}
