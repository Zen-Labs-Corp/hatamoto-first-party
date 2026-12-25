package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestDeliveryMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/014_delivery.sql")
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
	if stmts != 26 || alters != 22 || tables != 2 || indexes != 2 {
		t.Fatalf("%d statements (%d alter, %d table, %d index), want 26 (22, 2, 2)", stmts, alters, tables, indexes)
	}
	for _, want := range []string{
		"ADD COLUMN includes_delivery boolean",
		"ADD COLUMN delivery_countries text[]",
		"ADD COLUMN pickup_allowed boolean",
		"ADD COLUMN pickup_text text",
		"ADD COLUMN perks_text text",
		"ADD COLUMN perks_code text",
		"ADD COLUMN confirm_text text",
		"ADD COLUMN fulfilment text CHECK (fulfilment IN ('delivery','pickup'))",
		"ADD COLUMN delivery_address jsonb",
		"CREATE TABLE delivery_runs (",
		"UNIQUE (tier, date, name)",
		"CREATE TABLE delivery_items (",
		"state IN ('open','closed')",
		"state IN ('to_send','sent','to_collect','collected','hold','problem')",
		"PRIMARY KEY (run, member)",
		"ADD CONSTRAINT tiers_check CHECK (",
		"ADD CONSTRAINT members_plan_interval_check CHECK (plan_interval IN ('month','quarter','year'))",
		"ADD CONSTRAINT pending_claims_plan_interval_check CHECK (plan_interval IN ('month','quarter','year'))",
		"ADD CONSTRAINT import_rows_plan_interval_check CHECK (plan_interval IS NULL OR plan_interval IN ('month','quarter','year'))",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, col := range []string{"email", "tax", "card"} {
		if regexp.MustCompile(`(?m)^\s+\w*` + col + `\w* `).MatchString(sql) {
			t.Errorf("column %q must not be stored", col)
		}
	}
	for _, ref := range regexp.MustCompile(`REFERENCES [^,\n]*`).FindAllString(sql, -1) {
		if !strings.HasSuffix(ref, "ON DELETE CASCADE") {
			t.Errorf("%q needs ON DELETE CASCADE", ref)
		}
	}
}
