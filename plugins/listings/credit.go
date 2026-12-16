package main

import (
	"math"
	"strconv"
	"strings"
)

// creditTerms are the owner's figures, never visitor input.
type creditTerms struct {
	APRbp     int
	FeesMinor int64
	FinalPct  int
}

// creditExample is one representative example, every amount in minor units.
type creditExample struct {
	PriceMinor, DepositMinor, CreditMinor, FeesMinor, FinalMinor int64
	Months, RegularCount                                         int
	Regular, Last                                                int64 // Last is 0 when every payment equals Regular
	TotalPayable                                                 int64
	RateBP, APRbp                                                int // fixed rate a year and APR, hundredths of a percent
}

// maxCreditPriceMinor is the largest price the example works on, 100,000,000 units.
const maxCreditPriceMinor = 100_000_000_00

// creditMaths works one example out in minor units. APR is the effective yearly
// rate: the monthly rate is (1+APR)^(1/12)-1. Only the annuity factor uses a
// float; payments are rounded to the minor unit and the last payment takes the
// difference, so the parts always add up to the total. ok is false when the
// inputs make no sensible example.
func creditMaths(price, deposit int64, months int, c creditTerms) (creditExample, bool) {
	if price < 1 || price > maxCreditPriceMinor || deposit < 0 || deposit >= price || months < 1 {
		return creditExample{}, false
	}
	credit := price - deposit
	fin := credit + c.FeesMinor
	final := (price*int64(c.FinalPct)*2 + 100) / 200 // half up
	if fin-final <= 0 {
		return creditExample{}, false
	}
	n := int64(months)
	var p, total int64
	if c.APRbp == 0 {
		total = fin - final
		p = (2*total + n) / (2 * n)
	} else {
		r := math.Pow(1+float64(c.APRbp)/10000, 1.0/12) - 1
		v := math.Pow(1+r, -float64(months))
		exact := (float64(fin) - float64(final)*v) * r / (1 - v)
		p, total = int64(math.Round(exact)), int64(math.Round(exact*float64(months)))
	}
	last := total - (n-1)*p
	if last <= 0 {
		// Rounding up overshot: pay the floor each month, the last takes the rest.
		p = total / n
		last = total - (n-1)*p
	}
	if p < 1 {
		return creditExample{}, false // too small to split into whole-unit payments
	}
	interest := total + final - fin
	rate := (2*interest*120000 + fin*n) / (2 * fin * n)
	ex := creditExample{
		PriceMinor: price, DepositMinor: deposit, CreditMinor: credit, FeesMinor: c.FeesMinor, FinalMinor: final,
		Months: months, RegularCount: months, Regular: p,
		TotalPayable: deposit + total + final, RateBP: int(rate), APRbp: c.APRbp,
	}
	if last != p {
		ex.RegularCount, ex.Last = months-1, last
	}
	return ex, true
}

// creditChoice is a deposit and a term inside the owner's bounds, with one
// plain sentence per value that had to change.
type creditChoice struct {
	DepositMinor int64
	Months       int
	Notes        []string
}

// creditTermsOf is the owner's figures from the settings.
func creditTermsOf(s settings) creditTerms {
	return creditTerms{APRbp: s.CreditAPRbp, FeesMinor: s.CreditFeesMinor, FinalPct: s.CreditFinalPct}
}

// depositBounds are the deposits a visitor may choose, in minor units on whole
// units: lo is the owner's minimum rounded up, hi leaves the final payment and
// one unit to finance, rounded down. ok is false when no deposit fits.
func depositBounds(price int64, s settings) (lo, hi int64, ok bool) {
	if price < 1 || price > maxCreditPriceMinor {
		return 0, 0, false
	}
	lo = (price*int64(s.CreditMinDepositPct) + 9999) / 10000 * 100
	final := (price*int64(s.CreditFinalPct)*2 + 100) / 200
	room := price - final - 100
	if room < 0 {
		return 0, 0, false
	}
	hi = room / 100 * 100
	return lo, hi, hi >= lo
}

// creditDefaults is the example shown first: the smallest deposit and 48
// months when listed, else the longest listed term.
func creditDefaults(price int64, s settings) (creditChoice, bool) {
	lo, _, ok := depositBounds(price, s)
	if !ok || len(s.CreditTerms) == 0 {
		return creditChoice{}, false
	}
	months := s.CreditTerms[len(s.CreditTerms)-1]
	for _, t := range s.CreditTerms {
		if t == 48 {
			months = 48
		}
	}
	return creditChoice{DepositMinor: lo, Months: months}, true
}

// clampCredit puts a visitor's deposit (minor units) and term inside the
// owner's bounds. A term moves to the nearest listed one, ties to the shorter.
func clampCredit(price, deposit int64, months int, s settings, currency string) (creditChoice, bool) {
	lo, hi, ok := depositBounds(price, s)
	if !ok || len(s.CreditTerms) == 0 {
		return creditChoice{}, false
	}
	var c creditChoice
	switch {
	case deposit < lo:
		deposit = lo
		c.Notes = append(c.Notes, "The deposit was raised to the minimum of "+formatMinor(lo, currency)+".")
	case deposit > hi:
		deposit = hi
		c.Notes = append(c.Notes, "The deposit was lowered to "+formatMinor(hi, currency)+".")
	}
	c.DepositMinor = deposit
	best := s.CreditTerms[0]
	for _, t := range s.CreditTerms[1:] {
		if absInt(t-months) < absInt(best-months) {
			best = t
		}
	}
	if best != months {
		c.Notes = append(c.Notes, "The term was set to "+strconv.Itoa(best)+" months.")
	}
	c.Months = best
	return c, true
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// formatMinor shows an amount with two decimals: £12,995.00.
func formatMinor(minor int64, currency string) string {
	return priceSymbol(currency) + groupDigits(int(minor/100)) + "." + strconv.FormatInt(100+minor%100, 10)[1:]
}

// percentText writes hundredths of a percent without trailing zeros: 990 is
// "9.9%", 513 "5.13%", 500 "5%".
func percentText(bp int) string {
	s := strconv.FormatFloat(float64(bp)/100, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s + "%"
}
