package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestCheckinMigrationShape(t *testing.T) {
	const file = "migrations/006_checkin.sql"
	if got := strings.Join(createdTables(t, file), " "); got != "stay_checkin stay_checkin_guests" {
		t.Errorf("tables = %q", got)
	}
	text := sqlLineComment.ReplaceAllString(readFile(t, file), "")
	if !strings.Contains(text, "status IN ('none', 'partial', 'done')") {
		t.Error("status CHECK lacks none, partial, done")
	}
	if !strings.Contains(text, "UNIQUE (booking_id, guest_no)") {
		t.Error("no UNIQUE (booking_id, guest_no)")
	}
	if regexp.MustCompile(`(?i)\bREFERENCES\b|FOREIGN KEY`).MatchString(text) {
		t.Error("no foreign key to stay_bookings")
	}
	for _, bad := range []string{"signature_expires_at", "hm-seal"} {
		if strings.Contains(text, bad) {
			t.Errorf("006 must not mention %s (the deletion date is computed, sealed text is opaque)", bad)
		}
	}
	if !strings.Contains(text, "guest_no int NOT NULL CHECK (guest_no BETWEEN 1 AND 20)") {
		t.Error("guest_no is not bounded by the booking's 20 adults")
	}
}
