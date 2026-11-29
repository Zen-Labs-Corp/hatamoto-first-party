package main

import (
	"strconv"
	"strings"
)

// Amounts are int64 minor units. The inventory layer has no formatter.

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

// formatMoney is a price as shown to guests: "EUR 462.00", "JPY 1200".
func formatMoney(c int64, cur string) string {
	return strings.ToUpper(cur) + " " + decimalAmount(c, cur)
}

// formatWhole rounds up to the whole unit: "EUR 417" for 41650.
func formatWhole(c int64, cur string) string {
	unit := int64(1)
	for range currencyExp(cur) {
		unit *= 10
	}
	return strings.ToUpper(cur) + " " + strconv.FormatInt((c+unit-1)/unit, 10)
}

// shortMoney is a price as a short label: "EUR 462" for whole units,
// "EUR 462.50" otherwise.
func shortMoney(c int64, cur string) string {
	unit := int64(1)
	for range currencyExp(cur) {
		unit *= 10
	}
	if c%unit == 0 {
		return strings.ToUpper(cur) + " " + strconv.FormatInt(c/unit, 10)
	}
	return formatMoney(c, cur)
}
