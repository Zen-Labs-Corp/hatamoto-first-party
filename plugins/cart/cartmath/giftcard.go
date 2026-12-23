package cartmath

// GiftPart is what a gift card of balance pays on an order of total: the whole
// total when the card covers it; otherwise the smaller of balance and total
// less minCharge, so the card payment never leaves Stripe less than its
// minimum charge. It is 0 when that is not positive: the card is not used.
// wholeOnly (Stripe Tax computes the tax on the total) refuses a card that
// covers only a part with Refusal{Code: "gctax"}. Amounts are minor units.
func GiftPart(total, balance, minCharge int64, wholeOnly bool) (int64, Refusal) {
	if total <= 0 || balance <= 0 {
		return 0, Refusal{}
	}
	if balance >= total {
		return total, Refusal{}
	}
	part := min(balance, total-minCharge)
	if part <= 0 {
		return 0, Refusal{}
	}
	if wholeOnly {
		return 0, Refusal{Code: "gctax"}
	}
	return part, Refusal{}
}
