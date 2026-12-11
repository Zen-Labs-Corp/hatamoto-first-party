package cartmath

import (
	"math"
	"testing"
)

func TestTaxLookup(t *testing.T) {
	tb := TaxTable{
		{Country: "GB", Class: "standard", BP: 2000, ShippingTaxed: true},
		{Country: "GB", Class: "reduced", BP: 500},
		{Country: "GB", Class: "zero", BP: 0},
		{Country: "ES", Class: "standard", BP: 2100},
		{Country: "ES", Region: "CN", Class: "standard", BP: 700},
		{Country: "FR", Class: "standard", BP: 2000},
	}
	for _, c := range []struct {
		country, region, class string
		bp                     int64
		ok                     bool
	}{
		{"GB", "", "", 2000, true},
		{"gb", "", "standard", 2000, true},
		{"GB", "", "reduced", 500, true},
		{"GB", "", "zero", 0, true},
		{"GB", "", "weird", 2000, true},
		{"ES", "", "", 2100, true},
		{"ES", "ES-CN", "", 700, true},
		{"ES", "cn", "", 700, true},
		{"ES", "MD", "", 2100, true},
		{"DE", "", "", 0, false},
		{"ES", "CN", "reduced", 0, false},
	} {
		bp, ok := tb.Lookup(c.country, c.region, c.class)
		if bp != c.bp || ok != c.ok {
			t.Errorf("Lookup(%q,%q,%q) = %d,%v want %d,%v", c.country, c.region, c.class, bp, ok, c.bp, c.ok)
		}
	}
	if got := tb.ShippingBP("GB", ""); got != 2000 {
		t.Errorf("ShippingBP GB = %d", got)
	}
	if got := tb.ShippingBP("FR", ""); got != 0 {
		t.Errorf("ShippingBP FR (not taxed) = %d, want 0", got)
	}
	if got := tb.ShippingBP("DE", ""); got != 0 {
		t.Errorf("ShippingBP DE = %d, want 0", got)
	}
}

func TestLineTaxes(t *testing.T) {
	lines := []TaxLine{{2400, 2000}, {850, 2000}, {495, 2000}}
	inc := LineTaxes(lines, true)
	// 3745 * 2000 / 12000 = 624.17 -> 624
	if SumTax(inc) != 624 {
		t.Errorf("inclusive sum = %d (%v), want 624", SumTax(inc), inc)
	}
	exc := LineTaxes(lines, false)
	// 3745 * 20% = 749
	if SumTax(exc) != 749 || exc[0] != 480 || exc[1] != 170 || exc[2] != 99 {
		t.Errorf("exclusive = %v, want [480 170 99]", exc)
	}
	// mixed rates: each group rounds on its own
	mixed := LineTaxes([]TaxLine{{1000, 2000}, {1000, 500}, {1000, 0}}, false)
	if mixed[0] != 200 || mixed[1] != 50 || mixed[2] != 0 {
		t.Errorf("mixed = %v", mixed)
	}
}

func TestLineTaxesLargestRemainder(t *testing.T) {
	// three lines of 1 at 20% exclusive: floors 0,0,0; group 0.6 -> 1 unit, first line wins the tie.
	got := LineTaxes([]TaxLine{{1, 2000}, {1, 2000}, {1, 2000}}, false)
	if got[0] != 1 || got[1] != 0 || got[2] != 0 {
		t.Errorf("ties = %v, want [1 0 0]", got)
	}
	// the larger remainder gets the unit: 4*0.2=0.8, 2*0.2=0.4, group 1.2 -> 1
	got = LineTaxes([]TaxLine{{2, 2000}, {4, 2000}}, false)
	if got[0] != 0 || got[1] != 1 {
		t.Errorf("remainder = %v, want [0 1]", got)
	}
	// parts always add up to the half-up group tax
	for n := int64(1); n < 40; n++ {
		ls := []TaxLine{{n, 700}, {n + 3, 700}, {2*n + 1, 700}}
		sum := ls[0].Amount + ls[1].Amount + ls[2].Amount
		want := (2*sum*700 + 10700) / (2 * 10700)
		if got := SumTax(LineTaxes(ls, true)); got != want {
			t.Errorf("n=%d sum = %d, want %d", n, got, want)
		}
	}
}

func TestLineTaxesEdges(t *testing.T) {
	// JPY has no minor unit: 1000 yen inclusive at 10% is 91.
	if got := SumTax(LineTaxes([]TaxLine{{1000, 1000}}, true)); got != 91 {
		t.Errorf("jpy = %d, want 91", got)
	}
	if got := SumTax(LineTaxes([]TaxLine{{500, 0}, {0, 2000}, {-5, 2000}}, false)); got != 0 {
		t.Errorf("zero rate or amount = %d, want 0", got)
	}
	if got := LineTaxes(nil, true); len(got) != 0 {
		t.Errorf("no lines = %v", got)
	}
	// 1e9 x 100 qty at 100% fits int64 with room to spare.
	big := int64(1_000_000_000) * 100
	if big*MaxBP > math.MaxInt64/2 {
		t.Fatal("overflow margin gone")
	}
	if got := SumTax(LineTaxes([]TaxLine{{big, MaxBP}}, false)); got != big {
		t.Errorf("big = %d, want %d", got, big)
	}
}

func TestClass(t *testing.T) {
	for in, want := range map[string]string{"": "standard", "x": "standard", "Reduced": "reduced", " zero ": "zero", "standard": "standard"} {
		if got := Class(in); got != want {
			t.Errorf("Class(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHasRegionRow(t *testing.T) {
	tb := TaxTable{{Country: "US", Class: "standard"}, {Country: "ES", Region: "ES-CN", Class: "standard"}}
	if tb.HasRegionRow("US") || !tb.HasRegionRow("es") || tb.HasRegionRow("GB") {
		t.Error("HasRegionRow wrong")
	}
}
