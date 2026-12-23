package main

import (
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

// moneyLabel is a price for a client page: "£245" with a known symbol, else
// "245 CHF".
func moneyLabel(cents int64, cur string) string {
	switch cur {
	case "GBP":
		return "£" + plainAmount(cents, cur)
	case "EUR":
		return "€" + plainAmount(cents, cur)
	case "USD":
		return "$" + plainAmount(cents, cur)
	}
	return plainAmount(cents, cur) + " " + cur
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
