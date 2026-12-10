package cartmath

import "math"

// Rate is one delivery rate of a zone (CONTRACT.md § 15 zones.rates).
type Rate struct {
	Key, Name        string
	Amount, FreeOver int64
	DaysMin, DaysMax int
}

// RateAmount is what the rate costs for an items total: nothing once the
// items reach a positive free_over threshold.
func RateAmount(r Rate, items int64) int64 {
	if r.FreeOver > 0 && items >= r.FreeOver {
		return 0
	}
	return r.Amount
}

// TaxIncluded is the VAT inside a gross total at a percent rate, rounded half
// up: total*rate/(100+rate). The percent is turned into basis points first so
// the sum itself is integer math.
func TaxIncluded(total int64, ratePercent float64) int64 {
	if total <= 0 || ratePercent <= 0 || math.IsNaN(ratePercent) || math.IsInf(ratePercent, 0) || ratePercent > 1000 {
		return 0
	}
	bp := int64(math.Round(ratePercent * 100))
	den := 10000 + bp
	num := total * bp
	return (2*num + den) / (2 * den)
}
