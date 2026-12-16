package main

import "testing"

func TestToMinor(t *testing.T) {
	cases := []struct {
		in, cur string
		want    int64
		ok      bool
	}{
		{"25", "GBP", 2500, true},
		{"25.5", "GBP", 2550, true},
		{"25.05", "GBP", 2505, true},
		{"0", "GBP", 0, true},
		{"1200", "JPY", 1200, true},
		{"10.5", "JPY", 0, false},
		{"3", "KWD", 3000, true},
		{"3.25", "KWD", 3250, true},
		{"25.555", "GBP", 0, false},
		{"", "GBP", 0, false},
		{"-5", "GBP", 0, false},
		{"1e3", "GBP", 0, false},
		{" 5", "GBP", 0, false},
		{"12345678", "GBP", 0, false},
		{"5.", "GBP", 0, false},
		{".5", "GBP", 0, false},
	}
	for _, c := range cases {
		got, ok := toMinor(c.in, c.cur)
		if got != c.want || ok != c.ok {
			t.Errorf("toMinor(%q, %s) = %d, %v; want %d, %v", c.in, c.cur, got, ok, c.want, c.ok)
		}
	}
}

func TestFormatAmount(t *testing.T) {
	cases := []struct {
		minor int64
		cur   string
		want  string
	}{
		{2500, "GBP", "£25"},
		{2550, "GBP", "£25.50"},
		{1000, "EUR", "€10"},
		{1000, "USD", "$10"},
		{931500, "GBP", "£9,315"},
		{100000000, "GBP", "£1,000,000"},
		{5, "GBP", "£0.05"},
		{1200, "JPY", "JPY 1200"},
		{3250, "KWD", "KWD 3.250"},
		{2500, "gbp", "£25"},
	}
	for _, c := range cases {
		if got := formatAmount(c.minor, c.cur); got != c.want {
			t.Errorf("formatAmount(%d, %s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
}

func TestCurrencyExp(t *testing.T) {
	for cur, want := range map[string]int{"GBP": 2, "JPY": 0, "KRW": 0, "XPF": 0, "KWD": 3, "TND": 3, "usd": 2} {
		if got := currencyExp(cur); got != want {
			t.Errorf("currencyExp(%s) = %d, want %d", cur, got, want)
		}
	}
}
