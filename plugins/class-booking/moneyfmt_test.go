package main

import "testing"

func TestFormatMoney(t *testing.T) {
	for _, c := range []struct {
		cents        int64
		cur          string
		money, whole string
		short        string
	}{
		{2200, "EUR", "EUR 22.00", "EUR 22", "EUR 22"},
		{2250, "eur", "EUR 22.50", "EUR 23", "EUR 22.50"},
		{5, "USD", "USD 0.05", "USD 1", "USD 0.05"},
		{1200, "JPY", "JPY 1200", "JPY 1200", "JPY 1200"},
		{1234, "KWD", "KWD 1.234", "KWD 2", "KWD 1.234"},
		{11900, "EUR", "EUR 119.00", "EUR 119", "EUR 119"},
	} {
		if got := formatMoney(c.cents, c.cur); got != c.money {
			t.Errorf("formatMoney(%d, %s) = %q, want %q", c.cents, c.cur, got, c.money)
		}
		if got := formatWhole(c.cents, c.cur); got != c.whole {
			t.Errorf("formatWhole(%d, %s) = %q, want %q", c.cents, c.cur, got, c.whole)
		}
		if got := shortMoney(c.cents, c.cur); got != c.short {
			t.Errorf("shortMoney(%d, %s) = %q, want %q", c.cents, c.cur, got, c.short)
		}
	}
}
