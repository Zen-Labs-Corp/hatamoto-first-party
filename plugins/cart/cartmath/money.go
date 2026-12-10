// Package cartmath is the cart's pure arithmetic: money in minor units, totals
// and purchase rules. It imports no SDK package.
package cartmath

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// zeroDecimal are the currencies whose smallest unit is the whole unit.
var zeroDecimal = map[string]bool{
	"BIF": true, "CLP": true, "DJF": true, "GNF": true, "JPY": true, "KMF": true, "KRW": true, "MGA": true,
	"PYG": true, "RWF": true, "UGX": true, "VND": true, "VUV": true, "XAF": true, "XOF": true, "XPF": true,
}

// threeDecimal currencies have a thousandth as minor unit.
var threeDecimal = map[string]bool{"BHD": true, "JOD": true, "KWD": true, "OMR": true, "TND": true}

var symbols = map[string]string{"GBP": "£", "EUR": "€", "USD": "$"}

// Exp is the number of decimals of a currency's minor unit.
func Exp(cur string) int {
	cur = strings.ToUpper(cur)
	switch {
	case zeroDecimal[cur]:
		return 0
	case threeDecimal[cur]:
		return 3
	}
	return 2
}

// maxIntDigits bounds the integer part so minor units always fit an int64.
const maxIntDigits = 9

// MinorUnits is the contract's minorUnits(text, currency) (CONTRACT.md § 18).
// It reads decimal text only (digits with an optional fraction; no sign,
// exponent or spaces) and never uses float math: the fraction is cut to the
// currency's decimals and rounded half-up on the next digit.
func MinorUnits(text, cur string) (int64, bool) {
	whole, frac, hasFrac := strings.Cut(text, ".")
	if whole == "" || len(whole) > maxIntDigits || !digits(whole) || (hasFrac && (frac == "" || !digits(frac))) {
		return 0, false
	}
	exp := Exp(cur)
	next := byte('0')
	if len(frac) > exp {
		next = frac[exp]
		frac = frac[:exp]
	}
	frac += strings.Repeat("0", exp-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, false
	}
	if next >= '5' {
		n++
	}
	return n, true
}

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// AmountText turns an entry attribute into the decimal text MinorUnits reads.
// A float64 is written as the shortest text that round-trips, so 1.005 stays
// "1.005". Booleans, nil, NaN, infinities and negatives are refused.
func AmountText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), true
	case json.Number:
		return x.String(), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
			return "", false
		}
		if x == 0 {
			return "0", true
		}
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case int:
		return amountInt(int64(x))
	case int64:
		return amountInt(x)
	}
	return "", false
}

func amountInt(n int64) (string, bool) {
	if n < 0 {
		return "", false
	}
	return strconv.FormatInt(n, 10), true
}

// Full writes minor units as shown with cents: "£29.00", "£7.50", "JPY 1200".
func Full(c int64, cur string) string {
	cur = strings.ToUpper(cur)
	prefix := cur + " "
	if s, ok := symbols[cur]; ok {
		prefix = s
	}
	return prefix + decimal(c, Exp(cur))
}

// Short is Full without decimals when the amount is whole: "£14", "£7.50".
func Short(c int64, cur string) string {
	exp := Exp(cur)
	unit := int64(1)
	for range exp {
		unit *= 10
	}
	if c%unit != 0 {
		return Full(c, cur)
	}
	cur = strings.ToUpper(cur)
	prefix := cur + " "
	if s, ok := symbols[cur]; ok {
		prefix = s
	}
	return prefix + strconv.FormatInt(c/unit, 10)
}

// Decimal is the amount as plain decimal text with no symbol: "14.00", "1200" for JPY.
func Decimal(c int64, cur string) string { return decimal(c, Exp(cur)) }

func decimal(c int64, exp int) string {
	s := strconv.FormatInt(c, 10)
	if exp == 0 {
		return s
	}
	if len(s) <= exp {
		s = strings.Repeat("0", exp-len(s)+1) + s
	}
	return s[:len(s)-exp] + "." + s[len(s)-exp:]
}
