package main

import (
	"strings"
	"testing"
)

func TestICalMigrationShape(t *testing.T) {
	const file = "migrations/005_ical.sql"
	got := strings.Join(createdTables(t, file), " ")
	want := "stay_ical_feeds stay_ical_events stay_ical_clashes stay_notes stay_email_templates"
	if got != want {
		t.Errorf("tables = %q, want %q", got, want)
	}
	text := sqlLineComment.ReplaceAllString(readFile(t, file), "")
	for _, s := range []string{"UNIQUE (feed_id, uid)", "source IN ('direct', 'ical')", "DROP CONSTRAINT stay_nights_check",
		"stay_nights_owner", "ical_token_sha256"} {
		if !strings.Contains(text, s) {
			t.Errorf("005 lacks %s", s)
		}
	}
	for _, s := range []string{"stay_ical_exports", "staff_note", "arrived_at", "departed_at", "ALTER TABLE stay_bookings"} {
		if strings.Contains(text, s) {
			t.Errorf("005 must not contain %s", s)
		}
	}
	contract := readFile(t, "CONTRACT.md")
	for _, s := range []string{"## 20. admin-ical additions", "`stay_email_templates`"} {
		if !strings.Contains(contract, s) {
			t.Errorf("CONTRACT.md lacks %s", s)
		}
	}
}
