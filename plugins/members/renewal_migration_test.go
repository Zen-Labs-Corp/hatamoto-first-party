package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestRenewalMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/017_renewal_date.sql")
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
	body := regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(sql, "")
	var stmts, alters, tables, indexes int
	for _, s := range strings.Split(body, ";") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		stmts++
		switch {
		case strings.HasPrefix(s, "ALTER TABLE"):
			alters++
		case strings.HasPrefix(s, "CREATE TABLE"):
			tables++
		case strings.HasPrefix(s, "CREATE INDEX"):
			indexes++
		}
	}
	if stmts != 4 || alters != 4 || tables != 0 || indexes != 0 {
		t.Fatalf("%d statements (%d alter, %d table, %d index), want 4 (4, 0, 0)", stmts, alters, tables, indexes)
	}
	for _, want := range []string{
		"ADD COLUMN renews_month integer CHECK (renews_month BETWEEN 1 AND 12)",
		"ADD COLUMN renews_day integer CHECK (renews_day BETWEEN 1 AND 28)",
		"ADD COLUMN instalments_end_at_renewal boolean NOT NULL DEFAULT false",
		"(renews_month IS NULL) = (renews_day IS NULL)",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("migration lacks %q", want)
		}
	}
}
