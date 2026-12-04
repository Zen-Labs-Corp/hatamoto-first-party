package main

import (
	"net/url"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const maxAskRunes = 500

// serveCancel is POST /my-booking/cancel, the one route of the manage page
// (contract section 7). intent=cancel (or none) cancels under the cancellation
// rule; intent=ask mails the hotel and changes nothing. A bad token goes back to
// the manage page, which answers it like any unknown booking.
func serveCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, ok := readFlowSettings()
	if !ok || !s.stripeReady() && !s.keylessOpen() {
		return see303(pathBook, nil) // online booking opens soon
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
	if !ok {
		return manage("")
	}
	_, canCancel, askUs := refundFor(b.refund(), hotelToday(s.Loc))
	switch strings.TrimSpace(v.Get(fIntent)) {
	case "ask":
		msg := plainText(v.Get("message"), false)
		if b.Status != "confirmed" || !askUs || msg == "" || utf8.RuneCountInString(msg) > maxAskRunes {
			return manage("")
		}
		if err := enqueueMail(mailAsk, b.ID, msg); err != nil {
			return manage(stepTryAgain)
		}
		return manage(stepAsked)
	case "", "cancel":
		if b.Status == "cancelled" {
			return manage(stepCancelled) // a repeated post: already done
		}
		if b.Status != "confirmed" || !canCancel {
			return manage("")
		}
		res, err := cancelBooking(b.ID, "guest")
		switch {
		case err == nil && res.Outcome == cancelDone:
			return manage(stepCancelled)
		case res.Outcome == cancelRefused:
			return manage("")
		}
		return manage(stepTryAgain)
	}
	return manage("")
}
