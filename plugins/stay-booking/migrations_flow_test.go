package main

import (
	"regexp"
	"strings"
	"testing"
)

var createTable = regexp.MustCompile(`(?m)^CREATE TABLE (\w+) \(`)

// createdTables lists the tables a migration file creates, in order.
func createdTables(t *testing.T, file string) []string {
	t.Helper()
	var out []string
	for _, m := range createTable.FindAllStringSubmatch(sqlLineComment.ReplaceAllString(readFile(t, file), ""), -1) {
		out = append(out, m[1])
	}
	return out
}

func TestBookingsMigrationShape(t *testing.T) {
	const file = "migrations/003_bookings.sql"
	got := strings.Join(createdTables(t, file), " ")
	want := "stay_bookings stay_extras stay_booking_extras stay_meta stay_mail_queue"
	if got != want {
		t.Errorf("tables = %q, want %q", got, want)
	}
	text := sqlLineComment.ReplaceAllString(readFile(t, file), "")
	for _, s := range []string{"'held', 'confirmed', 'cancelled', 'expired', 'failed', 'attention', 'no_show', 'arrived', 'departed'"} {
		if !strings.Contains(text, s) {
			t.Errorf("status CHECK lacks %s", s)
		}
	}
	for _, k := range []string{"stay_bookings_code_key UNIQUE (code)", "stay_bookings_secret_key UNIQUE (secret)", "stay_bookings_pay_code_key UNIQUE (pay_code)"} {
		if !strings.Contains(text, k) {
			t.Errorf("missing %s", k)
		}
	}
	if !strings.Contains(text, "ADD COLUMN IF NOT EXISTS cancel_days_before") {
		t.Error("no cancel_days_before column")
	}
	if regexp.MustCompile(`ADD COLUMN (IF NOT EXISTS )?code\b`).MatchString(text) {
		t.Error("003 must not add stay_rate_plans.code: 002 ships it")
	}
	if strings.Contains(strings.ToUpper(text), "FOREIGN KEY") {
		t.Error("no foreign keys to room or rate copies")
	}
	for _, c := range []string{"room_type_id text NOT NULL,", "rate_plan_id bigint,"} {
		if !strings.Contains(text, c) {
			t.Errorf("stay_bookings lost %q (no REFERENCES to copied rows)", c)
		}
	}
}

func TestPaymentsMigrationShape(t *testing.T) {
	const file = "migrations/004_payments.sql"
	got := strings.Join(createdTables(t, file), " ")
	if want := "stay_payments stay_webhook_events"; got != want {
		t.Errorf("tables = %q, want %q", got, want)
	}
	text := sqlLineComment.ReplaceAllString(readFile(t, file), "")
	if strings.Contains(text, "stay_payment_events") {
		t.Error("the table is stay_webhook_events")
	}
	for _, w := range []string{"PRIMARY KEY (provider, event_id)", "stay_payments_session_key UNIQUE (session_id)"} {
		if !strings.Contains(text, w) {
			t.Errorf("missing %s", w)
		}
	}
	if regexp.MustCompile(`(?i)\b\w*(card|pan|cvc|cvv)\w*\s+(text|int|bigint|varchar)`).MatchString(text) {
		t.Error("a column looks like card data")
	}
}
