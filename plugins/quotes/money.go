package main

import (
	"errors"
	"strconv"
	"strings"
)

// Amounts are int64 minor units, integer maths only.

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

// clientMoney is a price on the customer page: "£2,950" and "£1,713.60" for
// pounds (whole amounts drop the pence), the code and a plain decimal for
// every other currency.
func clientMoney(c int64, cur string) string {
	if !strings.EqualFold(cur, "GBP") {
		return formatMoney(c, cur)
	}
	s := decimalAmount(c, cur)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, pence, _ := strings.Cut(s, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if pence == "00" {
		return sign + "£" + whole
	}
	return sign + "£" + whole + "." + pence
}

// taxName is the label of the tax row on the customer page and copy; the
// rate is the only tax setting, and the default is VAT.
const taxName = "VAT"

// Bounds that make int64 overflow impossible: qty_h * price <= 1e17 and
// every line and the subtotal stay within +-1e12, so sub*10000 <= 1e16.
const (
	maxAmountMinor    = int64(1e12)
	maxQtyH           = int64(1e7)
	maxUnitPriceMinor = int64(1e10)
)

var errTooLarge = errors.New("the quote total is too large")

// moneyLine is one quote line as the maths sees it. QtyH is in hundredths.
type moneyLine struct {
	QtyH, UnitPriceMinor int64
	Optional, Ticked     bool
}

// depositRule is the resolved deposit rule: none, fixed or percent.
type depositRule struct {
	Rule       string
	Percent    int
	FixedMinor int64
}

// totals are the computed amounts of one quote version.
type totals struct {
	SubtotalMinor, TaxMinor, TotalMinor, DepositMinor int64
	// ExtrasMinor is the sum of the optional lines that are not ticked.
	ExtrasMinor int64
}

// divRound is n/d rounded half away from zero. d must be > 0.
func divRound(n, d int64) int64 {
	if n < 0 {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}

// lineTotal is qty (hundredths) times unit price, rounded to a minor unit.
func lineTotal(l moneyLine) (int64, error) {
	if l.QtyH < 1 || l.QtyH > maxQtyH || l.UnitPriceMinor > maxUnitPriceMinor || l.UnitPriceMinor < -maxUnitPriceMinor {
		return 0, errTooLarge
	}
	t := divRound(l.QtyH*l.UnitPriceMinor, 100)
	if t > maxAmountMinor || t < -maxAmountMinor {
		return 0, errTooLarge
	}
	return t, nil
}

// computeTotals sums the included lines (non-optional, or optional and
// ticked), applies tax and resolves the deposit.
func computeTotals(lines []moneyLine, taxBP int, inclusive bool, dep depositRule) (totals, error) {
	var t totals
	for _, l := range lines {
		lt, err := lineTotal(l)
		if err != nil {
			return totals{}, err
		}
		switch {
		case !l.Optional || l.Ticked:
			t.SubtotalMinor += lt
			if t.SubtotalMinor > maxAmountMinor || t.SubtotalMinor < -maxAmountMinor {
				return totals{}, errTooLarge
			}
		default:
			t.ExtrasMinor += lt
		}
	}
	sub, bp := t.SubtotalMinor, int64(taxBP)
	if inclusive {
		t.TotalMinor = sub
		t.TaxMinor = sub - divRound(sub*10000, 10000+bp)
	} else {
		t.TaxMinor = divRound(sub*bp, 10000)
		t.TotalMinor = sub + t.TaxMinor
	}
	switch dep.Rule {
	case "fixed":
		t.DepositMinor = min(dep.FixedMinor, t.TotalMinor)
	case "percent":
		t.DepositMinor = divRound(t.TotalMinor*int64(dep.Percent), 100)
	}
	t.DepositMinor = max(t.DepositMinor, 0)
	return t, nil
}
