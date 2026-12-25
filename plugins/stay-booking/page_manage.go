package main

import (
	"net/url"

	"hatamoto.dev/sdk"
)

// manageSteps are the messages the cancel route sends the guest back with.
var manageSteps = map[string]string{
	stepCancelled:   "Your booking is cancelled.",
	stepAsked:       "Thank you. We received your message and will get back to you by email.",
	stepBalanceDone: "Thank you. We'll email you when the payment arrives.",
	stepBalanceFail: "Nothing was charged. Please try again.",
	stepTryAgain:    "We could not cancel the booking just now. Nothing was changed. Please try again in a moment.",
}

// pageManage is /my-booking?t=<token>, Screen 6: the booking, what a
// cancellation would give back (before the button), and the cancel or the "Ask
// us" form. The token is the booking's own; a bad one and a booking that was
// never confirmed look the same as an unknown booking.
func pageManage(p sdk.PageContext, s flowSettings) sdk.PageContext {
	st, problem := stateFromQuery(p.Query, hotelToday(s.Loc), newNightLimit(s.Base))
	if problem != "" || st.Token == "" {
		return notice(p, s, "bad_link")
	}
	b, ok := bookingByToken(st.Token, kindBooking)
	if !ok {
		return notice(p, s, "not_found")
	}
	switch {
	case b.Status == "held":
		return noticeLink(p, s, "bad_link", pathDetails+"?"+stepState{Token: st.Token}.query().Encode(), "Back to your booking")
	case b.Status == "attention":
		return notice(p, s, "attention")
	case !isConfirmed(b.Status) && b.Status != "cancelled":
		return notice(p, s, "not_found")
	}
	return placeBlock(p, "stay_manage", manageContent(s, b, st))
}

// manageContent is the Screen 6 content. Every figure comes from the booking
// and from refundFor, never from the request.
func manageContent(s flowSettings, b *bookingView, st stepState) map[string]any {
	guests := plural(b.Adults, "adult")
	if b.Children > 0 {
		guests += ", " + plural(b.Children, "child")
	}
	c := map[string]any{
		"code":   b.Code,
		"room":   "Your room",
		"dates":  dateRange(b.CheckIn, b.CheckOut),
		"guests": guests,
		"plan":   plainText(b.RatePlanName, false),
		"token":  st.Token,
	}
	f := factFor(b.RoomTypeID)
	if f.Name != "" {
		c["room"] = f.Name
	}
	at := nounsOf(f.Kind).AtPlace
	if f.home() && f.Registration != "" {
		c["registration"] = "Registration no. " + f.Registration
	}
	if msg, ok := manageSteps[st.Step]; ok {
		c["message"] = msg
		c["failed"] = st.Step == stepTryAgain
	}
	switch {
	case b.PaidCents > 0 && b.BalanceCents > 0:
		c["paid"] = "Paid " + formatMoney(b.PaidCents, b.Currency) + " (card), " + shortMoney(b.BalanceCents, b.Currency) + " " + at
	case b.PaidCents > 0:
		c["paid"] = "Paid " + formatMoney(b.PaidCents, b.Currency) + " (card)"
	default:
		c["paid"] = "Pay " + shortMoney(b.BalanceCents, b.Currency) + " " + at
	}
	if key, err := hmacSecret(); err == nil {
		c["ics_href"] = routePrefix + "/ics/" + url.PathEscape(signCode(key, kindICS, b.Secret))
	}
	if href := newCheckinLinker(hotelToday(s.Loc)).path(b.Secret, b.Status, b.CheckOut); href != "" {
		c["checkin_href"] = href
	}
	if guideReady(f) {
		c["stay_href"] = stayPath(st.Token)
	}
	if b.CancelDeadline != "" {
		c["policy"] = "Free cancellation until " + shortDate(b.CancelDeadline) + "."
	} else {
		c["policy"] = "This rate cannot be refunded."
	}
	addBalance(c, b, st)
	if b.Status == "cancelled" {
		c["status_text"] = "This booking is cancelled."
		if b.RefundedCents > 0 {
			c["refund_text"] = formatMoney(b.RefundedCents, b.Currency) + " was refunded to your card."
		}
		return c
	}
	if b.Status != "confirmed" { // arrived, departed, no show: nothing to cancel
		return c
	}
	amount, canCancel, askUs := refundFor(b.refund(), hotelToday(s.Loc))
	c["can_cancel"], c["ask_us"] = canCancel, askUs
	switch {
	case canCancel && amount > 0:
		c["refund_text"] = "You get " + formatMoney(amount, b.Currency) + " back."
	case canCancel && b.CancelDeadline == "":
		c["refund_text"] = "No refund (non-refundable rate)."
	case canCancel:
		c["refund_text"] = "Nothing was paid online, so there is nothing to refund."
	case askUs:
		c["refund_text"] = "The free cancellation date has passed. Ask us and we will see what we can do."
	default:
		c["refund_text"] = "This booking can no longer be cancelled online."
	}
	return c
}

// addBalance puts the balance block of a whole-home booking in the content: the
// amount and date owed, the pay button and, once a payment session is open, the
// link to it. A booking without a balance step gets nothing. The amount is the
// booking's balance_cents, never the request's.
func addBalance(c map[string]any, b *bookingView, st stepState) {
	if b.BalanceDue == "" || b.Status == "cancelled" {
		return
	}
	if b.BalancePaidAt != "" {
		c["balance"] = "Balance paid. Thank you."
		return
	}
	if !owesBalance(b) {
		return
	}
	c["balance"] = "Balance of " + formatMoney(b.BalanceCents, b.Currency) + " due by " + fullDate(b.BalanceDue) + "."
	c["balance_note"] = "We send a reminder 7 days and 1 day before the due date. Unpaid after that, we'll contact you before anything changes."
	c["can_pay_balance"] = true
	if st.Step != stepBalancePay {
		return
	}
	if open, err := openBalancePayment(b.ID); err == nil && open != nil && checkoutURLOK(open.CheckoutURL) {
		c["balance_href"] = open.CheckoutURL
	}
}
