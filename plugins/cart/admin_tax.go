package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// maxTaxPlaces is the most places (country and region) the tax table holds:
// 100 places x 3 classes, inside the admin body cap.
const maxTaxPlaces = 100

// taxPlace is one place of the Tax tab: the rates of its three classes in basis
// points. The zero class is always 0.
type taxPlace struct {
	Country       string `json:"country"`
	Region        string `json:"region"`
	Standard      int64  `json:"standard"`
	Reduced       int64  `json:"reduced"`
	Zero          int64  `json:"zero"`
	ShippingTaxed bool   `json:"shipping_taxed"`
}

type taxIn struct {
	Places []taxPlace `json:"places"`
}

// replaceTaxSQL makes the table equal to $1 in one statement: upsert the given
// rows, delete the rest.
const replaceTaxSQL = `WITH n AS (SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(country text, region text, class text, rate_bp int, shipping_taxed boolean)),
u AS (INSERT INTO tax_rates (country, region, class, rate_bp, shipping_taxed) SELECT country, region, class, rate_bp, shipping_taxed FROM n
  ON CONFLICT (country, region, class) DO UPDATE SET rate_bp = EXCLUDED.rate_bp, shipping_taxed = EXCLUDED.shipping_taxed RETURNING 1),
d AS (DELETE FROM tax_rates t WHERE NOT EXISTS (SELECT 1 FROM n WHERE n.country = t.country AND n.region = t.region AND n.class = t.class) RETURNING 1)
SELECT (SELECT count(*) FROM u) + (SELECT count(*) FROM d)`

// groupPlaces folds table rows into places, in table order.
func groupPlaces(t cartmath.TaxTable) []taxPlace {
	out := []taxPlace{}
	for _, r := range t {
		i := slices.IndexFunc(out, func(p taxPlace) bool { return p.Country == r.Country && p.Region == r.Region })
		if i < 0 {
			out = append(out, taxPlace{Country: r.Country, Region: r.Region})
			i = len(out) - 1
		}
		switch r.Class {
		case cartmath.ClassStandard:
			out[i].Standard, out[i].ShippingTaxed = r.BP, r.ShippingTaxed
		case cartmath.ClassReduced:
			out[i].Reduced = r.BP
		}
	}
	return out
}

// serveTax answers GET /admin/tax: the table as places, the tax settings the
// owner changes in Settings, and whether the one place is the virtual row.
func serveTax(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	t, virtual, err := loadTaxTable(f)
	if err != nil {
		return unavailable()
	}
	return jsonReply(200, map[string]any{
		"ok": true, "mode": f.taxMode(), "tax_id_collection": f.TaxIDs, "prices_include_tax": f.InclTax,
		"virtual": virtual, "places": groupPlaces(t),
	})
}

// validateTax normalises the places in place and lists every problem.
func validateTax(places []taxPlace) []string {
	var errs []string
	if len(places) > maxTaxPlaces {
		errs = append(errs, fmt.Sprintf("At most %d places", maxTaxPlaces))
	}
	seen := map[string]bool{}
	for i := range places {
		p := &places[i]
		n := i + 1
		p.Country = strings.ToUpper(strings.TrimSpace(p.Country))
		p.Region = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(p.Region), " ", ""))
		if len(p.Region) > 3 && p.Region[2] == '-' && strings.HasPrefix(p.Region, p.Country) {
			p.Region = p.Region[3:]
		}
		p.Zero = 0
		if !countryRe.MatchString(p.Country) {
			errs = append(errs, fmt.Sprintf("Place %d: the country is a two letter code like ES.", n))
		}
		if !taxRegionRe.MatchString(p.Region) {
			errs = append(errs, fmt.Sprintf("Place %d: the region is a state code like CN, or empty.", n))
		}
		if key := p.Country + "-" + p.Region; seen[key] {
			errs = append(errs, fmt.Sprintf("Place %d: %s is listed twice.", n, strings.TrimSuffix(key, "-")))
		} else {
			seen[key] = true
		}
		for _, bp := range []int64{p.Standard, p.Reduced} {
			if bp < 0 || bp > cartmath.MaxBP {
				errs = append(errs, fmt.Sprintf("Place %d: a rate is between 0 and 100 percent.", n))
				break
			}
		}
	}
	return errs
}

// serveTaxPost answers POST /admin/tax: it replaces the table with the places.
func serveTaxPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in taxIn
	if decodeBody(r, &in) != "" {
		return failReply(400, "bad request")
	}
	if errs := validateTax(in.Places); len(errs) > 0 {
		return jsonReply(400, map[string]any{"ok": false, "error": errs[0], "errors": errs})
	}
	rows := make([]taxRow, 0, 3*len(in.Places))
	for _, p := range in.Places {
		for _, c := range []struct {
			class string
			bp    int64
		}{{cartmath.ClassStandard, p.Standard}, {cartmath.ClassReduced, p.Reduced}, {cartmath.ClassZero, 0}} {
			rows = append(rows, taxRow{p.Country, p.Region, c.class, c.bp, p.ShippingTaxed})
		}
	}
	body, _ := json.Marshal(rows)
	if _, err := dbCount(replaceTaxSQL, string(body)); err != nil {
		return unavailable()
	}
	return jsonReply(200, map[string]any{"ok": true})
}
