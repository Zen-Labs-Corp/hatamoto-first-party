package main

import "testing"

func TestFormatMoney(t *testing.T) {
	for _, c := range []struct {
		cents int64
		cur   string
		money string
		whole string
	}{
		{46200, "EUR", "EUR 462.00", "EUR 462"},
		{41650, "EUR", "EUR 416.50", "EUR 417"},
		{5, "EUR", "EUR 0.05", "EUR 1"},
		{0, "EUR", "EUR 0.00", "EUR 0"},
		{1200, "JPY", "JPY 1200", "JPY 1200"},
		{12345, "kwd", "KWD 12.345", "KWD 13"},
	} {
		if got := formatMoney(c.cents, c.cur); got != c.money {
			t.Errorf("formatMoney(%d, %s) = %q, want %q", c.cents, c.cur, got, c.money)
		}
		if got := formatWhole(c.cents, c.cur); got != c.whole {
			t.Errorf("formatWhole(%d, %s) = %q, want %q", c.cents, c.cur, got, c.whole)
		}
	}
}
