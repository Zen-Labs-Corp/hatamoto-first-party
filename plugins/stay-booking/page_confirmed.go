package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// reconcileBudget is the time the confirmation page spends asking Stripe.
const reconcileBudget = 3 * time.Second

// pageConfirmed is /book/confirmed?t=<token>. A confirmed booking is shown
// from the database: what was paid is paid_cents, never a figure from the
// request. A held booking with an open session is checked once with Stripe
// (the webhook may not have arrived yet) and confirmed when it was paid.
func pageConfirmed(p sdk.PageContext, s flowSettings) sdk.PageContext {
	st, problem := stateFromQuery(p.Query, hotelToday(s.Loc), newNightLimit(s.Base))
	if problem != "" || st.Token == "" {
		return notice(p, s, "bad_link")
	}
	b, ok := bookingByToken(st.Token, kindBooking)
	if !ok {
		return notice(p, s, "not_found")
	}
	if b.Status == "held" {
		if b = reconcileHeld(s, b); b == nil {
			return notice(p, s, "error")
		}
	}
	switch b.Status {
	case "confirmed", "arrived", "departed", "no_show":
		return placeBlock(p, "stay_confirmed", confirmedContent(s, b, st.Token))
	case "cancelled":
		return notice(p, s, "cancelled")
	case "attention":
		return notice(p, s, "attention")
	case "held":
		if open, err := openPayment(b.ID); err == nil && open != nil {
			return placeBlock(p, "stay_confirmed", map[string]any{"pending": true,
				"reload_href": pathConfirmed + "?" + stepState{Token: st.Token}.query().Encode()})
		}
		return noticeLink(p, s, "bad_link", pathDetails+"?"+stepState{Token: st.Token}.query().Encode(), "Back to your booking")
	}
	return holdEnded(p, s, b) // expired, failed
}

// reconcileHeld asks Stripe once about the booking's open session. When it was
// paid for this booking, the booking is completed and read again. A Stripe or
// database trouble leaves the booking as it was (the webhook still comes); nil
// only when the booking cannot be read again.
func reconcileHeld(s flowSettings, b *bookingView) *bookingView {
	open, err := openPayment(b.ID)
	if err != nil || open == nil {
		return b
	}
	sess, err := stripeGetSessionBy(s, open.SessionID, newDeadline(reconcileBudget))
	if err != nil || sess.PaymentStatus != "paid" || sess.ID != open.SessionID || sess.ClientReference != b.PayCode {
		return b
	}
	if _, err := completeStripe(b, open.SessionID, sess.PaymentIntent, sess.AmountTotal, sess.Currency); err != nil {
		return b
	}
	key, err := hmacSecret()
	if err != nil {
		return nil
	}
	fresh, ok := bookingByToken(signCode(key, kindBooking, b.Secret), kindBooking)
	if !ok {
		return nil
	}
	return fresh
}

// confirmedContent is the confirmation screen: every figure from the booking.
func confirmedContent(s flowSettings, b *bookingView, tok string) map[string]any {
	c := map[string]any{
		"code":        b.Code,
		"room":        "Your room",
		"dates":       dateRange(b.CheckIn, b.CheckOut),
		"total":       formatMoney(b.TotalCents, b.Currency),
		"manage_href": pathManage + "?" + stepState{Token: tok}.query().Encode(),
		"times":       "Check-in from " + s.Base.CheckinFrom + ", check-out by " + s.Base.CheckoutBy,
	}
	if first, _, _ := strings.Cut(strings.TrimSpace(b.GuestName), " "); first != "" {
		c["first_name"] = capRunes(first, 40)
	}
	if b.GuestEmail != "" {
		c["email"] = b.GuestEmail
	}
	f := factFor(b.RoomTypeID)
	if f.Name != "" {
		c["room"] = f.Name
	}
	at := nounsOf(f.Kind).AtPlace
	if f.home() && f.Registration != "" {
		c["registration"] = "Registration no. " + f.Registration
	}
	if b.PaidCents > 0 {
		c["payment_text"] = "Paid " + formatMoney(b.PaidCents, b.Currency)
		if label, value, ok := balanceLine(b); ok && b.BalanceCents > 0 {
			c["balance_text"] = label + ": " + value
		} else if b.BalanceCents > 0 {
			c["balance_text"] = "Balance " + shortMoney(b.BalanceCents, b.Currency) + " " + at
		}
	} else {
		c["payment_text"] = "Pay " + shortMoney(b.BalanceCents, b.Currency) + " " + at
	}
	if b.CancelDeadline != "" {
		c["deadline_text"] = "Free cancellation until " + shortDate(b.CancelDeadline) + "."
	} else {
		c["deadline_text"] = "This rate cannot be refunded."
	}
	if key, err := hmacSecret(); err == nil {
		c["ics_href"] = routePrefix + "/ics/" + url.PathEscape(signCode(key, kindICS, b.Secret))
	}
	if guideReady(f) {
		c["stay_href"] = stayPath(tok)
	}
	l := newCheckinLinker(hotelToday(s.Loc))
	if href := l.path(b.Secret, b.Status, b.CheckOut); href != "" {
		c["checkin_href"] = href
		if l.days > 0 {
			c["checkin_note"] = "We also email you this link " + dayCount(l.days) + " before you arrive."
		}
	}
	return c
}

// dayCount is "1 day" or "3 days".
func dayCount(n int) string {
	if n == 1 {
		return "1 day"
	}
	return strconv.Itoa(n) + " days"
}

// dateRange writes a stay as "Fri 19 to Mon 22 Jun" (months on both sides
// when they differ).
func dateRange(in, out string) string {
	a, err1 := time.Parse(dateLayout, in)
	z, err2 := time.Parse(dateLayout, out)
	if err1 != nil || err2 != nil {
		return in + " to " + out
	}
	if a.Month() == z.Month() && a.Year() == z.Year() {
		return a.Format("Mon 2") + " to " + z.Format("Mon 2 Jan")
	}
	return a.Format("Mon 2 Jan") + " to " + z.Format("Mon 2 Jan")
}
