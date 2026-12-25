package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

// serveBalancePay is POST /my-booking/pay-balance: it opens (or reuses) a
// Stripe Checkout session for the unpaid balance of the booking the token
// names. The amount is balance_cents of that booking; nothing in the form but
// the token is read. The session is recorded as a balance payment before the
// guest is sent back to the manage page, so the webhook can find it.
func serveBalancePay(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, ok := readFlowSettings()
	if !ok {
		return see303(pathBook, nil)
	}
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return formError(status)
	}
	tok := formValue(v, qToken)
	manage := func(step string) sdk.HTTPResponse {
		q := url.Values{qToken: {tok}}
		if step != "" {
			q.Set(qStep, step)
		}
		return see303(pathManage, q)
	}
	b, ok := bookingByToken(tok, kindBooking)
	if !ok || !s.stripeReady() || !owesBalance(b) {
		return manage("")
	}
	open, err := openBalancePayment(b.ID)
	if err != nil {
		return formError(503)
	}
	if open != nil && open.Fresh && open.Amount == b.BalanceCents && checkoutURLOK(open.CheckoutURL) {
		return manage(stepBalancePay)
	}
	origin := siteOrigin()
	back := url.Values{qToken: {tok}}
	done := url.Values{qToken: {tok}, qStep: {stepBalanceDone}}
	title := strings.TrimSpace(s.Base.HotelName + " balance " + b.Code)
	id, page, err := stripeCreateSession(s, payIn{
		BookingID: b.ID, PayCode: b.PayCode, Email: b.GuestEmail, Title: capRunes(title, 120), Currency: b.Currency,
		Amount: b.BalanceCents, Kind: payKindBalance,
		SuccessURL: origin + pathManage + "?" + done.Encode(),
		CancelURL:  origin + pathManage + "?" + back.Encode(),
		ExpiresAt:  now().Add(sessionLife),
	})
	if err == nil && !checkoutURLOK(page) {
		err = errProviderBadAnswer
		_ = stripeExpireSession(s, id)
	}
	if err != nil {
		return manage(stepBalanceFail) // nothing charged
	}
	if err := recordPayment(b.ID, id, page, b.BalanceCents, b.Currency, payKindBalance); err != nil {
		_ = stripeExpireSession(s, id) // a session the books do not know must not take money
		return formError(503)
	}
	if open != nil { // an older session, another amount or ended, closed once the new one is recorded
		if !open.Fresh || stripeExpireSession(s, open.SessionID) == nil {
			_ = markPaymentExpired(open.ID)
		}
	}
	return manage(stepBalancePay)
}
