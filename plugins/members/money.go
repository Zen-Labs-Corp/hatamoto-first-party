package main

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Stripe amounts are integers in the currency's smallest unit. Most currencies
// have two decimals; these have none or three.
var (
	zeroDecimal  = map[string]bool{"BIF": true, "CLP": true, "DJF": true, "GNF": true, "JPY": true, "KMF": true, "KRW": true, "MGA": true, "PYG": true, "RWF": true, "UGX": true, "VND": true, "VUV": true, "XAF": true, "XOF": true, "XPF": true}
	threeDecimal = map[string]bool{"BHD": true, "JOD": true, "KWD": true, "OMR": true, "TND": true}
)

var (
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	amountRe   = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]+)?$`)
)

// maxMajorDigits keeps an amount far below int64 and below any real price.
const maxMajorDigits = 8

// decimals is the number of minor-unit places of a currency: 0, 2 or 3.
func decimals(cur string) int {
	switch c := strings.ToUpper(cur); {
	case zeroDecimal[c]:
		return 0
	case threeDecimal[c]:
		return 3
	}
	return 2
}

// parseAmount reads an owner-typed amount ("9", "9.50") into minor units. No
// sign, no thousands separator, no more places than the currency has.
func parseAmount(s, cur string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("amount is empty")
	}
	if !currencyRe.MatchString(cur) {
		return 0, errors.New("currency must be three capital letters")
	}
	if !amountRe.MatchString(s) {
		return 0, errors.New("amount must be digits with an optional decimal part")
	}
	places := decimals(cur)
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > places {
		return 0, errors.New("too many decimal places for " + cur)
	}
	if len(whole) > maxMajorDigits {
		return 0, errors.New("amount is too large")
	}
	frac += strings.Repeat("0", places-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, errors.New("amount is not a number")
	}
	return n, nil
}

// decimalAmount renders minor units as a plain decimal string ("50.00").
func decimalAmount(minor int64, cur string) string {
	places := decimals(cur)
	neg := minor < 0
	u := uint64(minor)
	if neg {
		u = -u
	}
	digits := strconv.FormatUint(u, 10)
	if places > 0 {
		for len(digits) <= places {
			digits = "0" + digits
		}
		digits = digits[:len(digits)-places] + "." + digits[len(digits)-places:]
	}
	if neg {
		digits = "-" + digits
	}
	return digits
}

// formatAmount renders minor units for people: "AUD 1,250.00".
func formatAmount(minor int64, cur string) string {
	d := decimalAmount(minor, cur)
	sign := ""
	if strings.HasPrefix(d, "-") {
		sign, d = "-", d[1:]
	}
	whole, frac, hasFrac := strings.Cut(d, ".")
	var grouped []byte
	for i := range len(whole) {
		if i > 0 && (len(whole)-i)%3 == 0 {
			grouped = append(grouped, ',')
		}
		grouped = append(grouped, whole[i])
	}
	out := sign + string(grouped)
	if hasFrac {
		out += "." + frac
	}
	return strings.ToUpper(cur) + " " + out
}

// shortAmount renders a price for the pricing page: "EUR 9" when whole,
// otherwise "EUR 9.50".
func shortAmount(minor int64, cur string) string {
	d := decimalAmount(minor, cur)
	if whole, frac, ok := strings.Cut(d, "."); ok && strings.Trim(frac, "0") == "" {
		d = whole
	}
	return strings.ToUpper(cur) + " " + d
}
