package main

import (
	"errors"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// extraUnitText is how the price of an extra reads next to its name.
var extraUnitText = map[string]string{"stay": "", "night": " a night", "guest": " per guest", "guest_night": " per guest and night"}

// pageRates is the rate and extras step of one room (Screen 3): the plans the
// room can be sold under for the stay, the extras, and a form that posts to the
// hold route. Nothing here is a price the form could change: the route prices
// the stay again.
func pageRates(p sdk.PageContext, s flowSettings, st stepState) sdk.PageContext {
	facts, err := roomFacts([]string{st.Room})
	if err != nil {
		return notice(p, s, "error")
	}
	room, ok := facts[st.Room]
	if !ok {
		return noticeBack(p, s, "bad_link", stayHref(stepState{Q: st.Q, Rate: st.Rate}))
	}
	plans, err := ratePlans()
	if err != nil {
		return notice(p, s, "error")
	}
	rates, err := roomRates(st.Q, st.Room)
	if errors.Is(err, errInvalidSearch) {
		return searchForm(p, stepState{}, hotelToday(s.Loc), problemMessage("dates", newNightLimit(s.Base)))
	}
	if err != nil {
		return notice(p, s, "error")
	}
	extras, err := listExtras(st.Q)
	if err != nil {
		return notice(p, s, "error")
	}
	key, err := hmacSecret()
	if err != nil {
		return notice(p, s, "error")
	}
	back := stayHref(stepState{Q: st.Q, Rate: st.Rate})
	var offered []map[string]any
	for _, pl := range plans {
		if q, ok := rates[pl.ID]; ok && q.OK && s.planSellable(pl.PayMode) {
			offered = append(offered, planCard(pl, q, st, s.Base.AllowPayAtHotel, room.Kind, hotelToday(s.Loc)))
		}
	}
	ruleLine := firstRuleText(plans, rates, st.Q, hotelToday(s.Loc))
	if len(offered) == 0 {
		if ruleLine != "" {
			return noticeRule(p, s, ruleLine, back)
		}
		return noticeBack(p, s, "no_rooms", back)
	}
	if len(offered) == 1 {
		offered[0]["checked"] = true // the only rate: Continue works at once
	}
	c := map[string]any{
		"back_href": back, "room_name": room.Name, "plans": offered, "extras": extraCards(extras, s.Base.Currency),
		"checkin": st.Q.CheckIn, "checkout": st.Q.CheckOut, "adults": strconv.Itoa(st.Q.Adults),
		"children": strconv.Itoa(st.Q.Children), "room": st.Room, "ft": formToken(key),
	}
	if t := offerTitle(st.Rate, hotelToday(s.Loc)); t != "" {
		c["offer"] = t
	}
	noun := nounsOf(room.Kind)
	if room.home() {
		c["back_label"] = "Back to " + noun.Rooms
	}
	switch st.Step {
	case stepTaken:
		c["problem"] = "Someone just booked the last one. Please choose another rate, another " + noun.Room + " or other dates."
	case stepRule:
		c["problem"] = "Those dates no longer work. Please choose again."
		if ruleLine != "" {
			c["problem"] = ruleLine
		}
	case stepNoRate:
		c["problem"] = "Choose a rate to continue."
	case stepExtraFull:
		c["problem"] = "That extra just sold out. Please choose again."
	case stepTryAgain:
		c["problem"] = "We are updating the calendar of this " + noun.Room + ". Please try again in a moment."
	}
	return placeBlock(p, "stay_rates", c)
}

// firstRuleText is the sentence of the first plan (in plan order) that a stay
// rule refuses, "" when none does.
func firstRuleText(plans []ratePlan, rates map[int64]quoteResult, q stayQuery, today string) string {
	for _, pl := range plans {
		if r, ok := rates[pl.ID]; ok && !r.OK {
			if t := ruleText(r.Reason, r.Rule, r.kind, q, today); t != "" {
				return t
			}
		}
	}
	return ""
}

// planCard is one rate plan of the form. key is the plan code the form posts.
func planCard(pl ratePlan, q quoteResult, st stepState, allowHotel bool, kind, today string) map[string]any {
	pay, inWindow := planPaymentFor(q, pl, kind, st.Q.CheckIn, today)
	at := nounsOf(kind).AtPlace // "at the hotel" for rooms
	card := map[string]any{"key": pl.Code, "name": pl.Name, "price": shortMoney(q.Total, q.Currency),
		"checked": pl.Code == st.Rate}
	if kind == kindHome { // a hotel room keeps its 0.2.1 step: totals only
		if t := quoteLinesText(q); t != "" {
			card["lines"] = t
		}
	}
	if d, ok := cancelDeadline(st.Q.CheckIn, pl); ok {
		card["policy"] = "Free cancellation until " + shortDate(d) + "."
	} else if pay.PayNow > 0 {
		card["policy"] = "Paid now. No refund if you cancel."
	} else {
		card["policy"] = "No refund if you cancel."
	}
	switch {
	case inWindow:
		card["pay_text"] = "Pay in full now (arrival within " + strconv.Itoa(pl.BalanceDaysBefore) + " days)."
	case pay.Mode == "deposit" && kind == kindHome:
		card["pay_text"] = "Pay " + shortMoney(pay.PayNow, q.Currency) + " now, " + shortMoney(pay.Balance, q.Currency) + " by " + shortDate(balanceDueDate(st.Q.CheckIn, pl)) + "."
	case pay.Mode == "pay_at_hotel":
		card["pay_text"] = "Pay " + at + "."
	case pay.Mode == "deposit":
		card["pay_text"] = "Pay " + shortMoney(pay.PayNow, q.Currency) + " now, " + shortMoney(pay.Balance, q.Currency) + " " + at + "."
	default:
		// The details step offers both buttons for a refundable plan when the
		// owner allows pay at hotel (see payButtons), so say so here too.
		if _, refundable := cancelDeadline(st.Q.CheckIn, pl); allowHotel && refundable {
			card["pay_text"] = "Pay now or " + at + "."
			break
		}
		card["pay_text"] = "Pay " + shortMoney(pay.PayNow, q.Currency) + " now."
	}
	return card
}

func extraCards(extras []extra, cur string) []map[string]any {
	var out []map[string]any
	for _, e := range extras {
		label := e.Name + ", " + shortMoney(e.PriceCents, cur) + extraUnitText[e.Unit]
		switch {
		case e.Left == 0:
			label += " (sold out)"
		case e.Left > 0:
			label += " (" + strconv.Itoa(e.Left) + " left)"
		}
		out = append(out, map[string]any{"id": strconv.FormatInt(e.ID, 10), "label": label, "disabled": e.Left == 0})
	}
	return out
}

// quoteLinesText is the price lines of a rate as one sentence ("2 nights x 120:
// 240; Cleaning: 60; Tax (included): 30"), what the mockup shows beside the
// rate. A city tax due at the property is left out (it is not in the total).
func quoteLinesText(q quoteResult) string {
	var parts []string
	for _, l := range q.Lines {
		label := l.Label
		switch l.Kind {
		case "city_tax_hotel":
			continue
		case "tax_included":
			label = "Tax (included)"
		}
		parts = append(parts, label+" "+formatMoney(l.Cents, q.Currency))
	}
	return strings.Join(parts, ", ")
}
