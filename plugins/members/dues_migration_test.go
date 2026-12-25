package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestDuesMigrationShape(t *testing.T) {
	raw, err := os.ReadFile("migrations/013_dues.sql")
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
	var stmts int
	for _, s := range strings.Split(body, ";") {
		if strings.TrimSpace(s) != "" {
			stmts++
		}
	}
	if stmts != 11 {
		t.Fatalf("%d statements, want 11", stmts)
	}
	for _, want := range []string{
		"ALTER TABLE tiers ADD COLUMN invoice_allowed boolean NOT NULL DEFAULT false;",
		"ADD COLUMN collection text CHECK (collection IN ('card','invoice'))",
		"ADD COLUMN billing_company text",
		"ADD COLUMN invoice_due_at timestamptz;",
		"CREATE TABLE invoices (",
		"CREATE TABLE renewal_reminders (",
		"PRIMARY KEY (member_id, period_end)",
		"CHECK (purpose IN ('confirm','signin','claim','invoice'))",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(sql, "invoice_event_at") {
		t.Error("members.invoice_event_at exists since 002")
	}
	for _, col := range []string{"email", "address", "tax"} {
		if regexp.MustCompile(`(?m)^\s+\w*` + col + `\w* `).MatchString(sql) {
			t.Errorf("billing detail column %q must not be stored", col)
		}
	}
	for _, ref := range regexp.MustCompile(`REFERENCES [^,\n]*`).FindAllString(sql, -1) {
		if !strings.HasSuffix(ref, "ON DELETE CASCADE") {
			t.Errorf("%q needs ON DELETE CASCADE", ref)
		}
	}
}
