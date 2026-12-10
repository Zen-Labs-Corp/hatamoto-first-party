package cartmath

// Line is one cart line priced from its product entry. OK is false when the
// product is gone or its price is unknown: the line is left out of the total.
type Line struct {
	Unit int64
	Qty  int
	OK   bool
}

// Subtotal is the int64 sum of Unit*Qty over the OK lines.
func Subtotal(lines []Line) int64 {
	var sum int64
	for _, l := range lines {
		if l.OK {
			sum += l.Unit * int64(l.Qty)
		}
	}
	return sum
}

// Gap is how much more the cart needs for free delivery. It reports false
// when no threshold is known, the threshold is not positive or is reached.
func Gap(subtotal, threshold int64, ok bool) (int64, bool) {
	if !ok || threshold <= 0 || subtotal >= threshold {
		return 0, false
	}
	return threshold - subtotal, true
}
