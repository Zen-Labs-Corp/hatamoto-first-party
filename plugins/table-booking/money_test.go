package main

import "testing"

func TestToMinor(t *testing.T) {
	cases := []struct {
		dec, cur string
		want     int64
		ok       bool
	}{
		{"85", "EUR", 8500, true},
		{"85.00", "EUR", 8500, true},
		{"85.50", "EUR", 8550, true},
		{"0.05", "EUR", 5, true},
		{"85.5", "EUR", 0, false},
		{"85", "JPY", 85, true},
		{"85.00", "JPY", 85, true},
		{"85.50", "JPY", 0, false},
		{"85", "KWD", 85000, true},
		{"85.25", "KWD", 85250, true},
		{"999999.99", "EUR", 99999999, true},
		{"1000000", "EUR", 0, false},
		{"999999", "KWD", 0, false},
		{"-5", "EUR", 0, false},
		{"", "EUR", 0, false},
		{"1e3", "EUR", 0, false},
		{" 5", "EUR", 0, false},
	}
	for _, c := range cases {
		got, ok := toMinor(c.dec, c.cur)
		if got != c.want || ok != c.ok {
			t.Errorf("toMinor(%q, %s) = %d, %v; want %d, %v", c.dec, c.cur, got, ok, c.want, c.ok)
		}
	}
}

func TestAmountText(t *testing.T) {
	for _, c := range []struct {
		cents int64
		cur   string
		want  string
	}{
		{2000, "EUR", "€20"}, {2050, "GBP", "£20.50"}, {500, "USD", "$5"},
		{2000, "CHF", "20 CHF"}, {85, "JPY", "85 JPY"}, {4000, "eur", "€40"},
	} {
		if got := amountText(c.cents, c.cur); got != c.want {
			t.Errorf("amountText(%d, %s) = %q, want %q", c.cents, c.cur, got, c.want)
		}
	}
}

func TestMoneyDecimal(t *testing.T) {
	for _, c := range []struct {
		cents int64
		cur   string
		dec   string
		plain string
	}{
		{1250, "EUR", "12.50", "12.50"}, {1200, "EUR", "12.00", "12"}, {5, "EUR", "0.05", "0.05"},
		{1200, "JPY", "1200", "1200"}, {1500, "KWD", "1.500", "1.500"},
	} {
		if got := decimalAmount(c.cents, c.cur); got != c.dec {
			t.Errorf("decimalAmount(%d, %s) = %q, want %q", c.cents, c.cur, got, c.dec)
		}
		if got := plainAmount(c.cents, c.cur); got != c.plain {
			t.Errorf("plainAmount(%d, %s) = %q, want %q", c.cents, c.cur, got, c.plain)
		}
	}
}
