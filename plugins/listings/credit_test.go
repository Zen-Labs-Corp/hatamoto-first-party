package main

import "testing"

// Fixtures were computed independently with 50 digit decimal arithmetic,
// rounding half up, and cross-checked.
func TestCreditMaths(t *testing.T) {
	cases := []struct {
		name               string
		price, deposit     int64
		apr                int
		months             int
		fees               int64
		finalPct           int
		regular            int64
		count              int
		last, final, total int64
		rate               int
	}{
		{"apr 9.9", 1299500, 150000, 990, 48, 0, 0, 28867, 47, 28847, 0, 1535596, 513},
		{"0 percent", 1299500, 150000, 0, 48, 0, 0, 23948, 47, 23944, 0, 1299500, 0},
		{"fees", 1299500, 150000, 990, 48, 19500, 0, 29356, 47, 29369, 0, 1559101, 513},
		{"final 30", 1299500, 150000, 990, 48, 0, 30, 22155, 47, 22179, 389850, 1603314, 661},
		{"0 percent fees", 1299500, 150000, 0, 48, 19500, 0, 24354, 47, 24362, 0, 1319000, 0},
		{"36 months", 1299500, 150000, 990, 36, 0, 0, 36810, 35, 36798, 0, 1475148, 509},
		{"even 0 percent", 1000000, 100000, 0, 48, 0, 0, 18750, 48, 0, 0, 1000000, 0},
	}
	for _, c := range cases {
		ex, ok := creditMaths(c.price, c.deposit, c.months, creditTerms{APRbp: c.apr, FeesMinor: c.fees, FinalPct: c.finalPct})
		if !ok {
			t.Errorf("%s: refused", c.name)
			continue
		}
		if ex.Regular != c.regular || ex.RegularCount != c.count || ex.Last != c.last || ex.FinalMinor != c.final ||
			ex.TotalPayable != c.total || ex.RateBP != c.rate || ex.CreditMinor != c.price-c.deposit || ex.APRbp != c.apr {
			t.Errorf("%s: got %+v", c.name, ex)
		}
		if got := ex.DepositMinor + ex.Regular*int64(ex.RegularCount) + ex.Last + ex.FinalMinor; got != ex.TotalPayable {
			t.Errorf("%s: parts add to %d, total %d", c.name, got, ex.TotalPayable)
		}
		interest := ex.TotalPayable - ex.PriceMinor - ex.FeesMinor
		if c.apr > 0 && interest <= 0 {
			t.Errorf("%s: interest %d", c.name, interest)
		}
	}
}

// A tiny credit over a long term must never give a negative or zero last payment.
func TestCreditMathsTiny(t *testing.T) {
	cases := []struct {
		name           string
		price, deposit int64
		months         int
		apr            int
		regular, last  int64
		count          int
		refused        bool
	}{
		{"2 units 60 months", 200, 100, 60, 0, 1, 41, 59, false},
		{"5 minor 60 months", 105, 100, 60, 0, 0, 0, 0, true},
		{"2 units 60 months apr", 200, 100, 60, 990, 1, 0, 0, false},
	}
	for _, c := range cases {
		ex, ok := creditMaths(c.price, c.deposit, c.months, creditTerms{APRbp: c.apr})
		if ok == c.refused {
			t.Errorf("%s: ok = %v", c.name, ok)
			continue
		}
		if !ok {
			continue
		}
		if ex.Regular < 1 || ex.Last < 0 {
			t.Errorf("%s: got %+v", c.name, ex)
		}
		if got := ex.DepositMinor + ex.Regular*int64(ex.RegularCount) + ex.Last + ex.FinalMinor; got != ex.TotalPayable {
			t.Errorf("%s: parts add to %d, total %d", c.name, got, ex.TotalPayable)
		}
		if c.apr == 0 && (ex.Regular != c.regular || ex.Last != c.last) {
			t.Errorf("%s: got %+v", c.name, ex)
		}
	}
}

func TestCreditMathsRefuses(t *testing.T) {
	ok := creditTerms{APRbp: 990}
	cases := []struct {
		name           string
		price, deposit int64
		months         int
		c              creditTerms
	}{
		{"price 0", 0, 0, 48, ok},
		{"deposit equals price", 100000, 100000, 48, ok},
		{"negative deposit", 100000, -1, 48, ok},
		{"months 0", 100000, 0, 0, ok},
		{"price over max", maxCreditPriceMinor + 1, 0, 48, ok},
		{"final too large", 100000, 99000, 48, creditTerms{APRbp: 990, FinalPct: 60}},
	}
	for _, c := range cases {
		if _, got := creditMaths(c.price, c.deposit, c.months, c.c); got {
			t.Errorf("%s: accepted", c.name)
		}
	}
}
