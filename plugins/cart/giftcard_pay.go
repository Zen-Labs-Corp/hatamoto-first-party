package main

import (
	sdk "hatamoto.dev/sdk"
)

// paidWhole is true for a stored order that a gift card pays in full and that
// needs no delivery: it is booked without a Stripe session. A delivery order
// still opens a session (of total 0, see sessionForm) so the buyer's address
// is collected.
func paidWhole(o *orderView) bool {
	return o.GiftcardTotal > 0 && o.Total == o.GiftcardTotal && o.Method != methodDelivery
}

// bookGiftOnly books an order the card pays whole, without Stripe: sellOrder
// with no payment intent and amount 0, the checkout email, and then 303 to the
// order page. A booking that cannot be made gives the hold back.
func bookGiftOnly(f flow, o *orderView, cartID string) sdk.HTTPResponse {
	p := paidIn{OrderID: o.ID, Amount: 0, Email: o.CheckoutEmail, ExpiryMonths: f.GiftExpiryMonths,
		OwnerMail: f.OwnerEmail != "", DownloadLimit: f.DownloadLimit, DownloadDays: f.DownloadDays}
	if o.DiscountOnce {
		p.EmailHash = emailHash(o.CheckoutEmail)
	}
	if _, err := sellOrder(p); err != nil {
		warnCode("gift card booking", err)
		_, _ = releaseHold(o.ID, "")
		return refuse(pathCheckout, "error", 0)
	}
	return see303(orderPath(o.Token), cartCookie(cartID))
}
