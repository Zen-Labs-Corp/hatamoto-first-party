package main

import (
	"slices"
	"strconv"
	"testing"
)

func creditInputSettings(terms ...int) settings {
	s := defaultSettings()
	if len(terms) > 0 {
		s.CreditTerms = terms
	}
	return s
}

func TestDepositBounds(t *testing.T) {
	s := creditInputSettings()
	lo, hi, ok := depositBounds(1299500, s)
	if !ok || lo != 130000 || hi != 1299500-100 {
		t.Errorf("bounds = %d %d %v", lo, hi, ok)
	}
	s.CreditFinalPct = 30 // final 389850, so hi = 1299500-389850-100 = 909550 -> 909500
	if _, hi, _ := depositBounds(1299500, s); hi != 909500 {
		t.Errorf("hi with final = %d", hi)
	}
	if _, _, ok := depositBounds(150, s); ok {
		t.Error("tiny price accepted")
	}
	if lo, _, _ := depositBounds(10050, creditInputSettings()); lo != 1100 {
		t.Errorf("lo rounds up to a whole unit: %d", lo)
	}
}

func TestClampCredit(t *testing.T) {
	s := creditInputSettings()
	c, ok := clampCredit(1299500, 50000, 48, s, "GBP")
	if !ok || c.DepositMinor != 130000 || c.Months != 48 ||
		!slices.Equal(c.Notes, []string{"The deposit was raised to the minimum of £1,300.00."}) {
		t.Errorf("low deposit: %+v", c)
	}
	c, _ = clampCredit(1299500, 1299500, 48, s, "GBP")
	if c.DepositMinor != 1299400 || !slices.Equal(c.Notes, []string{"The deposit was lowered to £12,994.00."}) {
		t.Errorf("high deposit: %+v", c)
	}
	c, _ = clampCredit(1299500, 200000, 48, s, "GBP")
	if c.DepositMinor != 200000 || len(c.Notes) != 0 {
		t.Errorf("in range: %+v", c)
	}
	for _, tc := range []struct{ in, want int }{{50, 48}, {42, 36}, {100, 60}, {1, 24}, {36, 36}} {
		c, _ := clampCredit(1299500, 200000, tc.in, s, "GBP")
		if c.Months != tc.want {
			t.Errorf("term %d -> %d, want %d", tc.in, c.Months, tc.want)
		}
		if (tc.in != tc.want) != (len(c.Notes) == 1 && c.Notes[0] == "The term was set to "+strconv.Itoa(tc.want)+" months.") {
			t.Errorf("term %d notes = %v", tc.in, c.Notes)
		}
	}
}

func TestCreditDefaults(t *testing.T) {
	c, ok := creditDefaults(1299500, creditInputSettings())
	if !ok || c.DepositMinor != 130000 || c.Months != 48 {
		t.Errorf("defaults = %+v", c)
	}
	if c, _ := creditDefaults(1299500, creditInputSettings(24, 36)); c.Months != 36 {
		t.Errorf("longest term = %d", c.Months)
	}
	if _, ok := creditDefaults(50, creditInputSettings()); ok {
		t.Error("tiny price accepted")
	}
}

func TestFormatMinor(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  string
	}{{28867, "GBP", "£288.67"}, {0, "GBP", "£0.00"}, {1535596, "EUR", "€15,355.96"}, {1299500, "GBP", "£12,995.00"}, {5, "USD", "$0.05"}} {
		if got := formatMinor(c.minor, c.cur); got != c.want {
			t.Errorf("formatMinor(%d,%s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
}

func TestPercentText(t *testing.T) {
	for bp, want := range map[int]string{990: "9.9%", 513: "5.13%", 500: "5%", 0: "0%", 9999: "99.99%"} {
		if got := percentText(bp); got != want {
			t.Errorf("percentText(%d) = %q, want %q", bp, got, want)
		}
	}
}
