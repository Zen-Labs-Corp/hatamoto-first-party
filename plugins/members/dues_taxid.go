package main

import "strings"

// Tax numbers on an invoice customer. Stripe validates them by type; a
// country it has no type for is kept as plain metadata on the customer.

var euVATCountries = map[string]bool{
	"AT": true, "BE": true, "BG": true, "HR": true, "CY": true, "CZ": true, "DK": true, "EE": true, "FI": true,
	"FR": true, "DE": true, "GR": true, "HU": true, "IE": true, "IT": true, "LV": true, "LT": true, "LU": true,
	"MT": true, "NL": true, "PL": true, "PT": true, "RO": true, "SK": true, "SI": true, "ES": true, "SE": true,
}

// taxType is the Stripe tax id type of a country, ok false when there is none.
func taxType(country string) (stripeType string, ok bool) {
	if euVATCountries[country] {
		return "eu_vat", true
	}
	switch country {
	case "GB":
		return "gb_vat", true
	case "CH":
		return "ch_vat", true
	case "NO":
		return "no_vat", true
	case "IS":
		return "is_vat", true
	}
	return "", false
}

// normTaxNumber cleans a typed tax number into the form Stripe expects for the
// country's type: no spaces, dots or dashes, upper case, the country prefix of
// an EU or UK number present (Greece uses EL). Other countries keep the text
// as typed, cleaned the same way.
func normTaxNumber(country, raw string) string {
	s := strings.ToUpper(strings.Map(func(r rune) rune {
		switch r {
		case ' ', '.', '-', '\t', '\u00a0':
			return -1
		}
		return r
	}, raw))
	typ, _ := taxType(country)
	prefix := country
	if country == "GR" {
		prefix = "EL"
	}
	switch typ {
	case "eu_vat", "gb_vat":
		if !strings.HasPrefix(s, prefix) {
			s = prefix + s
		}
	case "ch_vat": // CHE-123.456.789 MWST
		d := strings.TrimPrefix(s, "CHE")
		for _, suffix := range []string{"MWST", "TVA", "IVA"} {
			d = strings.TrimSuffix(d, suffix)
		}
		if len(d) == 9 {
			s = "CHE-" + d[:3] + "." + d[3:6] + "." + d[6:] + " MWST"
		}
	case "no_vat": // 123456789MVA
		d := strings.TrimPrefix(s, "NO")
		if !strings.HasSuffix(d, "MVA") {
			d += "MVA"
		}
		s = d
	case "is_vat":
		s = strings.TrimPrefix(s, "IS")
	}
	return s
}
