package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Amounts are int64 minor units.

// zeroDecimal are the currencies whose smallest unit is the whole unit.
var zeroDecimal = map[string]bool{
	"BIF": true, "CLP": true, "DJF": true, "GNF": true, "JPY": true, "KMF": true, "KRW": true, "MGA": true,
	"PYG": true, "RWF": true, "UGX": true, "VND": true, "VUV": true, "XAF": true, "XOF": true, "XPF": true,
}

// threeDecimal currencies have a thousandth as minor unit.
var threeDecimal = map[string]bool{"BHD": true, "JOD": true, "KWD": true, "OMR": true, "TND": true}

// currencyExp is the number of decimals of a currency's minor unit.
func currencyExp(cur string) int {
	cur = strings.ToUpper(cur)
	switch {
	case zeroDecimal[cur]:
		return 0
	case threeDecimal[cur]:
		return 3
	}
	return 2
}

// decimalAmount writes minor units as a decimal string: "12.50", "1200" for JPY.
func decimalAmount(cents int64, cur string) string {
	exp := currencyExp(cur)
	neg := cents < 0
	if neg {
		cents = -cents
	}
	s := strconv.FormatInt(cents, 10)
	if exp > 0 {
		if len(s) <= exp {
			s = strings.Repeat("0", exp-len(s)+1) + s
		}
		s = s[:len(s)-exp] + "." + s[len(s)-exp:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// plainAmount is a price as the menu shows it: "68" when whole, "38.50"
// otherwise, no currency code.
func plainAmount(cents int64, cur string) string {
	unit := int64(1)
	for range currencyExp(cur) {
		unit *= 10
	}
	if cents%unit == 0 {
		return strconv.FormatInt(cents/unit, 10)
	}
	return decimalAmount(cents, cur)
}

// maxTotalCents caps any amount the plugin charges or accepts as a price.
const maxTotalCents = 99_999_999

var entryPriceRe = regexp.MustCompile(`^(\d{1,6})(?:\.(\d{2}))?$`)

// toMinor parses an entry price ("85", "85.00") into minor units of cur. It
// refuses a fraction the currency cannot hold (JPY "85.50"), a fraction that is
// not two digits, a negative and anything above maxTotalCents.
func toMinor(dec, cur string) (int64, bool) {
	m := entryPriceRe.FindStringSubmatch(dec)
	if m == nil {
		return 0, false
	}
	whole, _ := strconv.ParseInt(m[1], 10, 64)
	frac := m[2]
	exp := currencyExp(cur)
	if frac == "" {
		frac = "00"
	}
	switch exp {
	case 0:
		if frac != "00" {
			return 0, false
		}
		frac = ""
	case 3:
		frac += "0"
	}
	minor := whole
	for range exp {
		minor *= 10
	}
	if frac != "" {
		f, _ := strconv.ParseInt(frac, 10, 64)
		minor += f
	}
	if minor > maxTotalCents {
		return 0, false
	}
	return minor, true
}

// amountText is an amount for a guest: "€20", "£20.50", "$5" for the three
// symbol currencies, "20 CHF" for the rest.
func amountText(cents int64, cur string) string {
	cur = strings.ToUpper(cur)
	price := plainAmount(cents, cur)
	switch cur {
	case "EUR":
		return "€" + price
	case "GBP":
		return "£" + price
	case "USD":
		return "$" + price
	}
	return price + " " + cur
}
