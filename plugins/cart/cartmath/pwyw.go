package cartmath

import "strings"

// PWYWMaxFactor bounds a pay what you want amount at 100 times the suggested one.
const PWYWMaxFactor = 100

// PWYWRange is the lowest and highest amount a pay what you want variant
// takes, in minor units. Without a suggested amount the top is 100 times the
// minimum, or 100 times 100 minor units when the minimum is below that. limit
// caps the top (the money cap of the plugin).
func PWYWRange(lowest, suggested, limit int64) (lo, hi int64) {
	base := suggested
	if base <= 0 {
		base = max(lowest, 100)
	}
	hi = limit
	if base <= limit/PWYWMaxFactor {
		hi = base * PWYWMaxFactor
	}
	return lowest, max(hi, lowest)
}

// PWYWAmount reads the buyer's decimal text and checks it against the range.
func PWYWAmount(text, cur string, lowest, suggested, limit int64) (int64, bool) {
	a, ok := MinorUnits(strings.TrimSpace(text), cur)
	if !ok {
		return 0, false
	}
	lo, hi := PWYWRange(lowest, suggested, limit)
	return a, a >= lo && a <= hi
}
