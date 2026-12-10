package cartmath

import (
	"math"
	"testing"
)

func TestMinorUnits(t *testing.T) {
	for _, c := range []struct {
		text, cur string
		want      int64
	}{
		{"1.005", "GBP", 101}, {"14", "GBP", 1400}, {"7.5", "GBP", 750}, {"19.99", "GBP", 1999},
		{"0.125", "GBP", 13}, {"0.124", "GBP", 12}, {"0", "GBP", 0}, {"007.10", "GBP", 710},
		{"1200", "JPY", 1200}, {"12.5", "JPY", 13}, {"12.4", "JPY", 12},
		{"1.2345", "KWD", 1235}, {"1.2344", "KWD", 1234}, {"999999999", "GBP", 99999999900},
	} {
		if got, ok := MinorUnits(c.text, c.cur); !ok || got != c.want {
			t.Errorf("MinorUnits(%q,%s) = %d,%v want %d", c.text, c.cur, got, ok, c.want)
		}
	}
	for _, bad := range []string{"", "-1", "1e3", "1.", ".5", "abc", " 1", "1234567890", "1,5", "+1"} {
		if _, ok := MinorUnits(bad, "GBP"); ok {
			t.Errorf("MinorUnits(%q) accepted", bad)
		}
	}
}

func TestAmountText(t *testing.T) {
	for _, c := range []struct {
		in   any
		want string
	}{{1.005, "1.005"}, {14.0, "14"}, {" 7.50 ", "7.50"}, {12, "12"}, {int64(3), "3"}, {0.0, "0"}} {
		if got, ok := AmountText(c.in); !ok || got != c.want {
			t.Errorf("AmountText(%v) = %q,%v want %q", c.in, got, ok, c.want)
		}
	}
	for _, bad := range []any{true, nil, math.NaN(), math.Inf(1), -1.5, -2, []any{}} {
		if _, ok := AmountText(bad); ok {
			t.Errorf("AmountText(%v) accepted", bad)
		}
	}
	text, _ := AmountText(1.005)
	if got, _ := MinorUnits(text, "GBP"); got != 101 {
		t.Errorf("1.005 float -> %d, want 101", got)
	}
}

func TestFullShort(t *testing.T) {
	for _, c := range []struct {
		cents       int64
		cur         string
		full, short string
	}{
		{2900, "GBP", "£29.00", "£29"}, {750, "GBP", "£7.50", "£7.50"}, {1400, "gbp", "£14.00", "£14"},
		{500, "EUR", "€5.00", "€5"}, {5, "USD", "$0.05", "$0.05"},
		{1200, "JPY", "JPY 1200", "JPY 1200"}, {2900, "CHF", "CHF 29.00", "CHF 29"},
		{1235, "KWD", "KWD 1.235", "KWD 1.235"},
	} {
		if got := Full(c.cents, c.cur); got != c.full {
			t.Errorf("Full(%d,%s) = %q want %q", c.cents, c.cur, got, c.full)
		}
		if got := Short(c.cents, c.cur); got != c.short {
			t.Errorf("Short(%d,%s) = %q want %q", c.cents, c.cur, got, c.short)
		}
	}
}

func TestDecimal(t *testing.T) {
	for _, c := range []struct {
		n    int64
		cur  string
		want string
	}{
		{1400, "GBP", "14.00"}, {3295, "GBP", "32.95"}, {5, "GBP", "0.05"}, {0, "gbp", "0.00"}, {100, "USD", "1.00"},
		{1200, "JPY", "1200"}, {1500, "KWD", "1.500"}, {3295, "JPY", "3295"}, {0, "JPY", "0"}, {1234, "KWD", "1.234"}, {7, "KWD", "0.007"},
	} {
		if got := Decimal(c.n, c.cur); got != c.want {
			t.Errorf("Decimal(%d, %s) = %q, want %q", c.n, c.cur, got, c.want)
		}
	}
}
