package main

import "math"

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
