package main

import (
	"net/http"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
)

// servePay is POST /book/pay: the client ticked the policy on the pay step. It
// reads only the token and the tick. The amount, the kind and the ref come
// from the held booking. It keeps the hold for the payment, opens one Checkout
// session (or reuses the open one) and sends the client back to the pay step,
// which links to it.
func servePay(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readHoldPost(r)
	if res != nil {
		return *res
	}
	b := p.Lookup.Booking
	switch {
	case b == nil && p.Lookup.Hold != nil && p.Lookup.Hold.Live:
		return p.backToDetails("") // the details are not saved yet
	case b == nil:
		return p.goneAt(stepGone)
	case b.Status == "confirmed" || b.Status == "arrived" || b.Status == "done" || b.Status == "no_show":
		return p.confirmedAt()
	case b.Status != "held":
		return p.goneAt(stepGone)
	case b.PaymentMode == "none":
		return p.backToDetails("")
	}
	if b.PaymentMode == "deposit" && b.DepositCents > 0 && b.VoucherCents >= b.DepositCents {
		return p.backToDetails("") // a voucher covers it: no card amount, no session
	}
	if p.V.Get("agree") != "1" {
		return p.backToDetails("agree")
	}
	keys := loadStripeKeys()
	if !keys.ready() {
		return p.goneAt(stepCall)
	}
	origin := siteOrigin()
	if origin == "" {
		return formError(http.StatusServiceUnavailable)
	}
	kind := b.PaymentMode
	expires := now().Add(stripeMinLife + time.Minute)
	start, err := startPay(b.ID, kind, expires.Add(holdSlack))
	switch {
	case err != nil:
		return formError(http.StatusServiceUnavailable)
	case !start.Found:
		return p.goneAt(stepGone)
	case start.Open:
		return p.backToDetails("")
	}
	dl := newDeadline(8 * time.Second)
	customer := ""
	if start.Customer != nil {
		customer = *start.Customer
	}
	if kind == "card" && customer == "" {
		if customer, err = stripeCreateCustomer(keys, start.Ref, idemKey("customer", b.ID, 0), dl); err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		if err := setCustomer(b.ID, customer); err != nil {
			return formError(http.StatusServiceUnavailable)
		}
	}
	in := sessionIn{
		Kind: kind, Ref: start.Ref, Currency: start.Currency,
		Success:   origin + pathConfirmed + "?" + url.Values{qToken: {signCode(p.Key, kindBooking, p.Secret)}}.Encode(),
		Cancel:    origin + pathDetails + "?" + url.Values{qToken: {p.Token}}.Encode(),
		ExpiresAt: expires, Idem: idemKey(kind, b.ID, start.Attempt),
	}
	amount := int64(0)
	if kind == "deposit" {
		in.Mode, in.Amount, in.Label = "payment", start.Cents, "Deposit, booking "+start.Ref
		amount = start.Cents
	} else {
		in.Mode, in.Customer = "setup", customer
		in.Submit = "If you miss the visit without cancelling, a " + plainAmount(start.Cents, start.Currency) + " " + start.Currency + " no-show fee is charged."
	}
	id, pageURL, err := stripeCreateSession(keys, in, dl)
	if err != nil || !checkoutURLOK(pageURL) {
		return formError(http.StatusServiceUnavailable)
	}
	if err := recordSession(b.ID, kind, id, pageURL, expires, amount, start.Currency); err != nil {
		_ = stripeExpireSession(keys, id, dl)
		return formError(http.StatusServiceUnavailable)
	}
	return p.backToDetails("")
}
