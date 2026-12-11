package main

import "testing"

func TestPlainAmount(t *testing.T) {
	for _, c := range []struct {
		cents int64
		cur   string
		want  string
	}{
		{6800, "EUR", "68"},
		{3850, "EUR", "38.50"},
		{0, "EUR", "0"},
		{1200, "JPY", "1200"},
		{12345, "KWD", "12.345"},
		{12000, "KWD", "12"},
	} {
		if got := plainAmount(c.cents, c.cur); got != c.want {
			t.Errorf("plainAmount(%d, %s) = %q, want %q", c.cents, c.cur, got, c.want)
		}
	}
}

func TestDecimalAmount(t *testing.T) {
	for _, c := range []struct {
		cents int64
		cur   string
		want  string
	}{
		{1250, "EUR", "12.50"},
		{5, "EUR", "0.05"},
		{0, "EUR", "0.00"},
		{1200, "JPY", "1200"},
		{12345, "KWD", "12.345"},
		{-250, "eur", "-2.50"},
	} {
		if got := decimalAmount(c.cents, c.cur); got != c.want {
			t.Errorf("decimalAmount(%d, %s) = %q, want %q", c.cents, c.cur, got, c.want)
		}
	}
}
