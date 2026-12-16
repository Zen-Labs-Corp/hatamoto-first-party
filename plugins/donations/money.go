package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Amounts are int64 minor units; the settings and the form speak whole units.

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

var unitsRe = regexp.MustCompile(`^\d{1,7}(\.\d{1,2})?$`)

// toMinor converts a decimal string of whole units ("25", "25.5") to minor
// units. It refuses anything else, and more decimals than the currency has.
func toMinor(units, cur string) (int64, bool) {
	if !unitsRe.MatchString(units) {
		return 0, false
	}
	exp := currencyExp(cur)
	whole, frac, _ := strings.Cut(units, ".")
	if len(frac) > exp {
		return 0, false
	}
	frac += strings.Repeat("0", exp-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// decimalAmount writes minor units as a decimal string: "12.50", "1200" for JPY.
func decimalAmount(minor int64, cur string) string {
	exp := currencyExp(cur)
	s := strconv.FormatInt(minor, 10)
	if exp > 0 {
		if len(s) <= exp {
			s = strings.Repeat("0", exp-len(s)+1) + s
		}
		s = s[:len(s)-exp] + "." + s[len(s)-exp:]
	}
	return s
}

var currencySymbol = map[string]string{"GBP": "£", "EUR": "€", "USD": "$"}

// formatAmount is an amount as shown to donors: "£25", "£25.50", "£9,315",
// "JPY 1200". Only GBP, EUR and USD have a symbol; whole amounts drop the
// decimals.
func formatAmount(minor int64, cur string) string {
	cur = strings.ToUpper(cur)
	sym, ok := currencySymbol[cur]
	if !ok {
		return cur + " " + decimalAmount(minor, cur)
	}
	whole, frac, _ := strings.Cut(decimalAmount(minor, cur), ".")
	whole = groupThousands(whole)
	if strings.Trim(frac, "0") == "" {
		return sym + whole
	}
	return sym + whole + "." + frac
}

// groupThousands inserts "," between groups of three digits.
func groupThousands(digits string) string {
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}
