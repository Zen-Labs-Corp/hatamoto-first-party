package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestResultsMigration(t *testing.T) {
	raw, err := os.ReadFile("migrations/002_results.sql")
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
	want := []string{"fx_mail_queue", "fx_manual_rows", "fx_result_tokens"}
	if !slices.Equal(tables, want) {
		t.Fatalf("tables %v, want %v", tables, want)
	}
	if !regexp.MustCompile(`(?i)ALTER TABLE\s+fx_results\b`).MatchString(code) {
		t.Fatal("migration does not alter fx_results")
	}
	if m := regexp.MustCompile(`(?i)\b(function|trigger|grant|extension|policy|schema|public|copy)\b|pg_`).FindString(code); m != "" {
		t.Fatalf("migration uses banned word %q", m)
	}
	for i, part := range strings.Split(code, "'") {
		if i%2 == 1 && strings.Contains(part, ";") {
			t.Fatalf("migration has a semicolon inside the string %q", part)
		}
	}
}
