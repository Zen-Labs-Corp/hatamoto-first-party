package main

import "testing"

func TestParseAmount(t *testing.T) {
	for _, c := range []struct {
		in, cur string
		want    int64
	}{
		{"9", "EUR", 900},
		{"9.00", "EUR", 900},
		{"9.5", "EUR", 950},
		{"0.05", "USD", 5},
		{" 12 ", "EUR", 1200},
		{"500", "JPY", 500},
		{"1.234", "KWD", 1234},
		{"99999999", "EUR", 9999999900},
	} {
		got, err := parseAmount(c.in, c.cur)
		if err != nil || got != c.want {
			t.Errorf("parseAmount(%q, %s) = %d, %v; want %d", c.in, c.cur, got, err, c.want)
			continue
		}
		if back, err := parseAmount(decimalAmount(got, c.cur), c.cur); err != nil || back != got {
			t.Errorf("round trip of %q %s: %d, %v", c.in, c.cur, back, err)
		}
	}
	for _, c := range []struct{ in, cur string }{
		{"", "EUR"}, {"-1", "EUR"}, {"+1", "EUR"}, {"9.001", "EUR"}, {"9.5", "JPY"}, {"abc", "EUR"},
		{"1,250.50", "EUR"}, {"1e3", "EUR"}, {".5", "EUR"}, {"9.", "EUR"}, {"100000000", "EUR"}, {"9", "eur"}, {"9", "EU"},
	} {
		if got, err := parseAmount(c.in, c.cur); err == nil {
			t.Errorf("parseAmount(%q, %s) = %d, want an error", c.in, c.cur, got)
		}
	}
}

func TestShortAmount(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  string
	}{
		{900, "EUR", "EUR 9"},
		{950, "EUR", "EUR 9.50"},
		{5, "usd", "USD 0.05"},
		{500, "JPY", "JPY 500"},
		{1234, "KWD", "KWD 1.234"},
		{2000, "KWD", "KWD 2"},
	} {
		if got := shortAmount(c.minor, c.cur); got != c.want {
			t.Errorf("shortAmount(%d, %s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
	if got := formatAmount(125000, "AUD"); got != "AUD 1,250.00" {
		t.Errorf("formatAmount = %q", got)
	}
}
