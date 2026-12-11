package main

import (
	"math"
	"regexp"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

// sqlTaxRates reads the whole tax table (at most 300 rows, see maxTaxPlaces).
const sqlTaxRates = `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY country, region, class), '[]'::jsonb) FROM tax_rates t`

var taxRegionRe = regexp.MustCompile(`^[A-Z0-9]{0,3}$`)

// taxRow is a tax_rates row as the database returns it.
type taxRow struct {
	Country       string `json:"country"`
	Region        string `json:"region"`
	Class         string `json:"class"`
	RateBP        int64  `json:"rate_bp"`
	ShippingTaxed bool   `json:"shipping_taxed"`
}

// loadTaxTable reads tax_rates. In table mode with no rows it returns the
// virtual standard row built from the 0.1 tax rate for the shop country, and
// true. Rows the contract does not allow are skipped.
func loadTaxTable(f flow) (cartmath.TaxTable, bool, error) {
	var rows []taxRow
	if err := dbJSON(sqlTaxRates, &rows); err != nil {
		return nil, false, err
	}
	var t cartmath.TaxTable
	for _, r := range rows {
		if !countryRe.MatchString(r.Country) || !taxRegionRe.MatchString(r.Region) ||
			(r.Class != cartmath.ClassStandard && r.Class != cartmath.ClassReduced && r.Class != cartmath.ClassZero) ||
			r.RateBP < 0 || r.RateBP > cartmath.MaxBP {
			continue
		}
		t = append(t, cartmath.TaxRow{Country: r.Country, Region: r.Region, Class: r.Class, BP: r.RateBP, ShippingTaxed: r.ShippingTaxed})
	}
	if len(t) == 0 && f.taxMode() == taxTable {
		bp := int64(math.Round(f.TaxRate * 100))
		return cartmath.TaxTable{{Country: f.Country, Class: cartmath.ClassStandard, BP: bp, ShippingTaxed: true}}, true, nil
	}
	return t, false, nil
}
