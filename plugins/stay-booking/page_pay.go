package main

import "hatamoto.dev/sdk"

// pagePay is /book/details?t=<token>&step=pay for a held booking: the link to
// Stripe Checkout while a session is open, else a form to start the payment
// again. The link is the stored Checkout URL and only that, and only after it
// passes checkoutURLOK; nothing else off-site is ever rendered.
func pagePay(p sdk.PageContext, s flowSettings, st stepState, b *bookingView) sdk.PageContext {
	open, err := openPayment(b.ID)
	if err != nil {
		return notice(p, s, "error")
	}
	c := map[string]any{"token": st.Token, "amount": shortMoney(b.PayNowCents, b.Currency)}
	if until := heldUntil(b, s.Loc); until != "" {
		c["held_until"] = until
		if f := factFor(b.RoomTypeID); f.home() {
			c["held_noun"] = nounsOf(f.Kind).Room
		}
	}
	switch {
	case open == nil:
		c["restart"] = true
		c["problem"] = "The payment is not open. Nothing was charged."
	case !checkoutURLOK(open.CheckoutURL):
		return notice(p, s, "error")
	default:
		c["pay_href"] = open.CheckoutURL
	}
	return placeBlock(p, "stay_pay", c)
}
