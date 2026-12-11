package cartmath

import (
	"sort"
	"strings"
)

// Tax classes (CONTRACT.md § 24 tax_rates.class). An empty or unknown class
// reads as standard.
const (
	ClassStandard = "standard"
	ClassReduced  = "reduced"
	ClassZero     = "zero"
	MaxBP         = 10000
)

// TaxRow is one rate of the tax table: a place (country, optional region), a
// class and a rate in basis points.
type TaxRow struct {
	Country, Region, Class string
	BP                     int64
	ShippingTaxed          bool
}

// TaxTable is the shop's tax rates.
type TaxTable []TaxRow

// Class normalises a tax class: anything but reduced and zero is standard.
func Class(s string) string {
	switch c := strings.ToLower(strings.TrimSpace(s)); c {
	case ClassReduced, ClassZero:
		return c
	}
	return ClassStandard
}

// rowAt finds the row of a place and class, region "" being the country row.
func (t TaxTable) rowAt(country, region, class string) (TaxRow, bool) {
	for _, r := range t {
		if strings.EqualFold(r.Country, country) && subdivisionCode(r.Region) == region && Class(r.Class) == class {
			return r, true
		}
	}
	return TaxRow{}, false
}

// find looks the region row up first, then the country row.
func (t TaxTable) find(country, region, class string) (TaxRow, bool) {
	class = Class(class)
	if region = subdivisionCode(region); region != "" {
		if r, ok := t.rowAt(country, region, class); ok {
			return r, true
		}
	}
	return t.rowAt(country, "", class)
}

// HasRegionRow reports whether any row of the country is for a region, so the
// rate then depends on where in the country the buyer is.
func (t TaxTable) HasRegionRow(country string) bool {
	for _, r := range t {
		if strings.EqualFold(r.Country, country) && subdivisionCode(r.Region) != "" {
			return true
		}
	}
	return false
}

// Lookup is the rate in basis points for a place and class; ok is false when
// the table has no row for it.
func (t TaxTable) Lookup(country, region, class string) (bp int64, ok bool) {
	r, ok := t.find(country, region, class)
	return r.BP, ok
}

// ShippingBP is the standard rate of the place when that row taxes shipping,
// else 0.
func (t TaxTable) ShippingBP(country, region string) int64 {
	if r, ok := t.find(country, region, ClassStandard); ok && r.ShippingTaxed {
		return r.BP
	}
	return 0
}

// TaxLine is one amount to tax: unit price times quantity, or the shipping.
// It is gross when the prices include tax, else net.
type TaxLine struct{ Amount, BP int64 }

// LineTaxes is the tax of every line. Lines with the same rate form a group
// whose tax is rounded half up (amount*bp/(10000+bp) inclusive, amount*bp/10000
// exclusive); it is spread over the lines by largest remainder, ties to the
// lower index, so the parts add up to the group tax.
func LineTaxes(lines []TaxLine, inclusive bool) []int64 {
	out := make([]int64, len(lines))
	groups := map[int64][]int{}
	var bps []int64
	for i, l := range lines {
		if l.BP <= 0 || l.Amount <= 0 {
			continue
		}
		if _, ok := groups[l.BP]; !ok {
			bps = append(bps, l.BP)
		}
		groups[l.BP] = append(groups[l.BP], i)
	}
	for _, bp := range bps {
		den := int64(MaxBP)
		if inclusive {
			den += bp
		}
		idx := groups[bp]
		var sum, floors int64
		rem := make([]int64, len(idx))
		for k, i := range idx {
			a := lines[i].Amount
			sum += a
			out[i] = a * bp / den
			rem[k] = a * bp % den
			floors += out[i]
		}
		left := (2*sum*bp+den)/(2*den) - floors
		order := make([]int, len(idx))
		for k := range order {
			order[k] = k
		}
		sort.SliceStable(order, func(x, y int) bool { return rem[order[x]] > rem[order[y]] })
		for k := 0; left > 0 && len(order) > 0; k = (k + 1) % len(order) {
			out[idx[order[k]]]++
			left--
		}
	}
	return out
}

// SumTax adds up per-line taxes.
func SumTax(t []int64) int64 {
	var n int64
	for _, v := range t {
		n += v
	}
	return n
}
