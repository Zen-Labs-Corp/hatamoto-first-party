package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestAllowanceCTEsGuardAndPlaceholders(t *testing.T) {
	args := []string{"$2::bigint", "$3", "$5", "$10", "$9"}
	sql := allowanceCTEs("hour", "room", args[0], args[1], args[2], args[3], args[4])
	for _, want := range []string{"spend_seq", "c2 AS (SELECT id, spend_seq FROM cb_customers WHERE id = $2::bigint)", "ms.status = 'active'",
		"k.kind = 'hour'", "applies_to = 'room'", "FILTER (WHERE k.delta > 0) > now()"} {
		if !strings.Contains(sql, want) {
			t.Errorf("fragment lacks %q", want)
		}
	}
	// every placeholder in the fragment is one the caller passed
	left := sql
	for _, a := range args {
		left = strings.ReplaceAll(left, a, "")
	}
	if strings.Contains(left, "$") {
		t.Errorf("a placeholder the caller does not pass: %q", regexp.MustCompile(`\$\d+`).FindString(left))
	}
	for _, bad := range []string{"UPDATE cb_credits", "DELETE FROM cb_credits"} {
		if strings.Contains(sql, bad) {
			t.Errorf("fragment contains %q: the ledger is append-only", bad)
		}
	}
}

func TestHourlyHoldSQLSpendsUnderTheGuard(t *testing.T) {
	for _, want := range []string{"y.spend_seq = c2.spend_seq", "hold_seq = $8::bigint", "INSERT INTO cb_credits", "EXISTS (SELECT 1 FROM ls)"} {
		if !strings.Contains(hourlyHoldSQL, want) {
			t.Errorf("hourlyHoldSQL lacks %q", want)
		}
	}
	if !strings.Contains(hourlyHoldSQL, "price_cents, allowance_used, card_amount)") {
		t.Error("the booking insert must list exactly the split columns (no membership_id)")
	}
	if n := strings.Count(hourlyHoldSQL, "$"); n == 0 || regexp.MustCompile(`\$1[1-9]`).MatchString(hourlyHoldSQL) {
		t.Error("placeholders beyond $10")
	}
}

func TestMoneyStep(t *testing.T) {
	for cur, want := range map[string]int{"EUR": 1, "usd": 1, "JPY": 1, "KWD": 10, "bhd": 10, "OMR": 10} {
		if got := moneyStep(cur); got != want {
			t.Errorf("%s: step %d, want %d", cur, got, want)
		}
	}
}
