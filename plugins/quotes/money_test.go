package main

import (
	"errors"
	"testing"
)

func TestDivRound(t *testing.T) {
	for _, c := range []struct{ n, d, want int64 }{
		{5, 10, 1}, {-5, 10, -1}, {4, 10, 0}, {-4, 10, 0}, {15, 10, 2}, {-15, 10, -2}, {0, 7, 0}, {7, 3, 2}, {-7, 3, -2},
	} {
		if got := divRound(c.n, c.d); got != c.want {
			t.Errorf("divRound(%d,%d) = %d, want %d", c.n, c.d, got, c.want)
		}
	}
}

func TestMoneyLineTotal(t *testing.T) {
	for _, c := range []struct{ q, p, want int64 }{
		{100, 65000, 65000}, {1600, 10750, 172000}, {150, 333, 500}, {150, -333, -500},
	} {
		got, err := lineTotal(moneyLine{QtyH: c.q, UnitPriceMinor: c.p})
		if err != nil || got != c.want {
			t.Errorf("lineTotal(%d,%d) = %d, %v, want %d", c.q, c.p, got, err, c.want)
		}
	}
	if _, err := lineTotal(moneyLine{QtyH: maxQtyH, UnitPriceMinor: maxUnitPriceMinor}); !errors.Is(err, errTooLarge) {
		t.Errorf("1e7 x 1e10 err = %v, want errTooLarge", err)
	}
	if _, err := lineTotal(moneyLine{QtyH: 0, UnitPriceMinor: 1}); err == nil {
		t.Error("qty 0 accepted")
	}
}

func TestMoneyTotals(t *testing.T) {
	blueprint := []moneyLine{
		{QtyH: 100, UnitPriceMinor: 65000},
		{QtyH: 100, UnitPriceMinor: 295000},
		{QtyH: 100, UnitPriceMinor: 148000},
		{QtyH: 1600, UnitPriceMinor: 10750},
		{QtyH: 100, UnitPriceMinor: 34000, Optional: true, Ticked: true},
		{QtyH: 100, UnitPriceMinor: 89000, Optional: true},
	}
	pct20 := depositRule{Rule: "percent", Percent: 20}
	for _, c := range []struct {
		name      string
		lines     []moneyLine
		bp        int
		inclusive bool
		dep       depositRule
		want      totals
	}{
		{"blueprint net 20%", blueprint, 2000, false, pct20, totals{714000, 142800, 856800, 171360, 89000}},
		{"blueprint no tax", blueprint, 0, false, pct20, totals{714000, 0, 714000, 142800, 89000}},
		{"blueprint inclusive", blueprint, 2000, true, pct20, totals{714000, 119000, 714000, 142800, 89000}},
		{"tax half rounds up", []moneyLine{{QtyH: 100, UnitPriceMinor: 5}}, 1000, false, depositRule{Rule: "none"}, totals{5, 1, 6, 0, 0}},
		{"negative tax half", []moneyLine{{QtyH: 100, UnitPriceMinor: -5}}, 1000, false, depositRule{Rule: "none"}, totals{-5, -1, -6, 0, 0}},
		{"fixed", blueprint, 2000, false, depositRule{Rule: "fixed", FixedMinor: 50000}, totals{714000, 142800, 856800, 50000, 89000}},
		{"fixed above total", []moneyLine{{QtyH: 100, UnitPriceMinor: 1000}}, 0, false, depositRule{Rule: "fixed", FixedMinor: 5000}, totals{1000, 0, 1000, 1000, 0}},
		{"percent 100", blueprint, 2000, false, depositRule{Rule: "percent", Percent: 100}, totals{714000, 142800, 856800, 856800, 89000}},
		{"percent rounds", []moneyLine{{QtyH: 100, UnitPriceMinor: 15}}, 0, false, depositRule{Rule: "percent", Percent: 10}, totals{15, 0, 15, 2, 0}},
		{"discount line", []moneyLine{{QtyH: 100, UnitPriceMinor: 10000}, {QtyH: 100, UnitPriceMinor: -2500}}, 0, false, pct20, totals{7500, 0, 7500, 1500, 0}},
	} {
		got, err := computeTotals(c.lines, c.bp, c.inclusive, c.dep)
		if err != nil || got != c.want {
			t.Errorf("%s: got %+v, %v, want %+v", c.name, got, err, c.want)
		}
	}
	if _, err := computeTotals([]moneyLine{{QtyH: maxQtyH, UnitPriceMinor: maxUnitPriceMinor}}, 0, false, pct20); err == nil {
		t.Error("oversized line accepted")
	}
	edge := moneyLine{QtyH: 10000, UnitPriceMinor: maxUnitPriceMinor}
	if _, err := computeTotals([]moneyLine{edge}, 0, false, pct20); err != nil {
		t.Errorf("line at the bound rejected: %v", err)
	}
	if _, err := computeTotals([]moneyLine{edge, edge}, 0, false, pct20); !errors.Is(err, errTooLarge) {
		t.Errorf("subtotal over the bound: err = %v", err)
	}
}

func TestMoneyFormat(t *testing.T) {
	for _, c := range []struct {
		n    int64
		cur  string
		want string
	}{
		{171360, "GBP", "GBP 1713.60"}, {171360, "EUR", "EUR 1713.60"}, {1200, "JPY", "JPY 1200"}, {-5, "eur", "EUR -0.05"}, {1234, "KWD", "KWD 1.234"},
	} {
		if got := formatMoney(c.n, c.cur); got != c.want {
			t.Errorf("formatMoney(%d,%s) = %q, want %q", c.n, c.cur, got, c.want)
		}
	}
}

func TestClientMoney(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  string
	}{
		{295000, "GBP", "£2,950"}, {856800, "gbp", "£8,568"}, {171360, "GBP", "£1,713.60"}, {65000, "GBP", "£650"},
		{5, "GBP", "£0.05"}, {100000000, "GBP", "£1,000,000"}, {-12345, "GBP", "-£123.45"},
		{46200, "EUR", "EUR 462.00"}, {1200, "JPY", "JPY 1200"},
	} {
		if got := clientMoney(c.minor, c.cur); got != c.want {
			t.Errorf("clientMoney(%d, %s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
}
