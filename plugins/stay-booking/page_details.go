package main

import (
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// pageDetails is /book/details?t=<token>: the held booking's price breakdown
// and the guest form. The booking row is the source of every number; nothing
// is priced from the query.
func pageDetails(p sdk.PageContext, s flowSettings) sdk.PageContext {
	st, problem := stateFromQuery(p.Query, hotelToday(s.Loc), newNightLimit(s.Base))
	if problem != "" || st.Token == "" {
		return notice(p, s, "bad_link")
	}
	b, ok := bookingByToken(st.Token, kindBooking)
	if !ok {
		return notice(p, s, "not_found")
	}
	switch b.Status {
	case "held":
	case "confirmed", "arrived", "departed", "no_show":
		return noticeLink(p, s, "confirmed", pathConfirmed+"?"+stepState{Token: st.Token}.query().Encode(), "View your booking")
	case "cancelled":
		return notice(p, s, "cancelled")
	case "attention":
		return notice(p, s, "attention")
	default: // expired, failed
		return holdEnded(p, s, b)
	}
	if !b.HoldLive {
		return holdEnded(p, s, b)
	}
	if st.Step == stepPay {
		return pagePay(p, s, st, b)
	}
	card, hotel := payButtons(b, s)
	if !card && !hotel {
		return notice(p, s, "opens_soon")
	}
	f := factFor(b.RoomTypeID)
	at := nounsOf(f.Kind).AtPlace
	c := map[string]any{
		"step": "Step 3 of 3", "token": st.Token, "stay": stayText(b), "lines": breakdownLines(b, at),
		"total": formatMoney(b.Quote.Total, b.Currency), "show_card": card, "show_hotel": hotel,
	}
	if until := heldUntil(b, s.Loc); until != "" {
		c["held_until"] = until
	}
	if f.home() {
		c["held_noun"] = nounsOf(f.Kind).Room
		c["hotel_label"] = "Pay on arrival"
	}
	if card {
		c["pay_now_label"] = "Pay " + shortMoney(b.PayNowCents, b.Currency) + " now"
		if b.PayMode == "deposit" {
			c["balance_text"] = "Balance " + shortMoney(b.BalanceCents, b.Currency) + " " + at
			if f.home() {
				if due := heldBalanceDue(b); due != "" {
					c["balance_text"] = "Balance due by " + shortDate(due) + ": " + shortMoney(b.BalanceCents, b.Currency)
				}
			}
		}
	}
	if st.Step == stepInvalid {
		c["problem"] = "Please check your name, a valid email address and the booking terms."
	}
	if st.Step == stepHotelCap {
		c["problem"] = "Pay at hotel is not available for this email address today. Please pay now, or try again tomorrow."
	}
	if b.Children > 0 {
		c["children_note"] = "Children under " + strconv.FormatInt(s.Base.ChildFreeUnderAge, 10) +
			" stay free: tell us and we adjust it at check-in."
	}
	return placeBlock(p, "stay_details", c)
}

// payButtons is which of the two buttons the guest gets: the card button for
// every plan but pay at hotel, and the pay at hotel button when the owner
// allows it and the plan is a pay at hotel plan or can be cancelled for a
// refund.
func payButtons(b *bookingView, s flowSettings) (card, hotel bool) {
	card = b.PayMode != "pay_at_hotel" && s.stripeReady()
	hotel = s.Base.AllowPayAtHotel && (b.PayMode == "pay_at_hotel" || b.CancelDeadline != "" && s.stripeReady())
	return card, hotel
}

// holdEnded tells the guest the room was let go, with a link back to the rates
// step of the same stay.
func holdEnded(p sdk.PageContext, s flowSettings, b *bookingView) sdk.PageContext {
	st := stepState{Q: stayQuery{CheckIn: b.CheckIn, CheckOut: b.CheckOut, Adults: b.Adults, Children: b.Children}, Room: b.RoomTypeID}
	if plans, err := ratePlans(); err == nil {
		for _, pl := range plans {
			if pl.ID == b.RatePlanID {
				st.Rate = pl.Code
			}
		}
	}
	return noticeLink(p, s, "hold_ended", stayHref(st), "Choose your room again")
}

// heldBalanceDue is the date the balance of a held whole-home deposit booking
// will be due once it is confirmed (check-in minus its plan's days), "" when
// the plan is unknown or cannot be read.
func heldBalanceDue(b *bookingView) string {
	plans, err := ratePlans()
	if err != nil {
		return ""
	}
	for _, pl := range plans {
		if pl.ID == b.RatePlanID {
			return balanceDueDate(b.CheckIn, pl)
		}
	}
	return ""
}

// breakdownLines are the booking's price lines as shown: amounts from the
// stored quote, the city tax due on site marked as such (at is "at the hotel"
// or "on arrival").
func breakdownLines(b *bookingView, at string) []map[string]string {
	lines := make([]map[string]string, 0, len(b.Quote.Lines))
	for _, l := range b.Quote.Lines {
		label := l.Label
		switch l.Kind {
		case "tax_included":
			label = "Tax (included)"
		case "city_tax_hotel":
			label = "City tax, paid " + at
		}
		lines = append(lines, map[string]string{"label": label, "amount": formatMoney(l.Cents, b.Currency)})
	}
	return lines
}

// stayText is "Double Flex, 10 May to 13 May, 2 adults".
func stayText(b *bookingView) string {
	t := shortDate(b.CheckIn) + " to " + shortDate(b.CheckOut) + ", " + plural(b.Adults, "adult")
	if b.Children > 0 {
		t += ", " + plural(b.Children, "child")
	}
	if b.RatePlanName != "" {
		t = b.RatePlanName + ", " + t
	}
	return t
}

// heldUntil is the hour the hold ends, in the hotel's time zone.
func heldUntil(b *bookingView, loc *time.Location) string {
	t, err := time.Parse(time.RFC3339, b.HoldUntil)
	if err != nil {
		return ""
	}
	return t.In(loc).Format("15:04")
}
