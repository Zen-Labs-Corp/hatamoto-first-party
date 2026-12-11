package main

import (
	"strings"
	"testing"
)

func TestParseAmountText(t *testing.T) {
	for _, c := range []struct {
		in, cur string
		want    int64
		ok      bool
	}{
		{"50", "EUR", 5000, true}, {"12.5", "EUR", 1250, true}, {"12.50", "EUR", 1250, true}, {"0.05", "EUR", 5, true},
		{"50", "JPY", 50, true}, {"5", "KWD", 5000, true}, {"1.234", "KWD", 1234, true},
		{"12.505", "EUR", 0, false}, {"1.5", "JPY", 0, false}, {"", "EUR", 0, false}, {".5", "EUR", 0, false},
		{"-5", "EUR", 0, false}, {"1e3", "EUR", 0, false}, {"1,5", "EUR", 0, false}, {"99999999", "EUR", 0, false},
	} {
		got, ok := parseAmountText(c.in, c.cur)
		if got != c.want || ok != c.ok {
			t.Errorf("parseAmountText(%q, %s) = %d, %v; want %d, %v", c.in, c.cur, got, ok, c.want, c.ok)
		}
	}
}

func TestStripeMinMinor(t *testing.T) {
	for cur, want := range map[string]int64{"EUR": 50, "USD": 50, "JPY": 50, "KWD": 500} {
		if got := stripeMinMinor(cur); got != want {
			t.Errorf("stripeMinMinor(%s) = %d, want %d", cur, got, want)
		}
	}
}

func TestVoucherBuySQLGuardWords(t *testing.T) {
	for _, sql := range []string{insertPendingVoucherSQL, voucherSecretByFormSQL, voucherServiceSQL, voucherStartSQL, recordVoucherSessionSQL} {
		assertGuardWords(t, sql)
		if strings.Contains(sql, ";") || strings.Contains(sql, "--") {
			t.Errorf("SQL holds ; or --: %.60q", sql)
		}
	}
	if strings.Contains(recordVoucherSessionSQL, "booking_id") {
		t.Error("a voucher purchase row names no booking")
	}
}
