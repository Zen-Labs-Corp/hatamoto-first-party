package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// serveHold is POST /book/hold, Screen 3 "Continue": it prices the stay again,
// holds a unit and creates the held booking, then sends the guest to the
// details page. Nothing is read from the form except the search, the room, the
// plan code and the extra ids; every price is the server's. A held unit is
// released again on every failure after it was taken.
func serveHold(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, ok := readFlowSettings()
	if !ok || !s.stripeReady() && !s.keylessOpen() {
		return see303(pathBook, nil) // online booking opens soon
	}
	origin := siteOrigin()
	if origin == "" {
		return formError(http.StatusServiceUnavailable) // the site address is not known: closed, not guessed
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	today := hotelToday(s.Loc)
	limit := newNightLimit(s.Base)
	st, problem := stateFromForm(v, today, limit)
	if problem == "rate" { // a malformed rate code: keep the search and the room, ask for a rate
		v.Del(fRate)
		st, problem = stateFromForm(v, today, limit)
	}
	if problem != "" || st.Q.CheckIn == "" || st.Room == "" {
		return see303(pathBook, nil)
	}
	st.Token, st.Step = "", ""
	ratesStep := func(step string) sdk.HTTPResponse {
		next := st
		next.Step = step
		return see303(pathBook, next.query())
	}
	key, err := hmacSecret()
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if v.Get("website") != "" || !tokenFresh(key, v.Get("ft")) {
		return ratesStep("") // a bot or a stale form: back to the step, silently
	}
	// The form token works once: a replayed form is a stale form.
	if first, err := consumeFormToken(v.Get("ft")); err != nil {
		return formError(http.StatusServiceUnavailable)
	} else if !first {
		return ratesStep("")
	}
	if full, err := holdCapReached(s.Base, st.Room); err != nil {
		return formError(http.StatusServiceUnavailable)
	} else if full {
		return ratesStep(stepTaken) // too many unpaid holds: try again later
	}
	plans, err := ratePlans()
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	plan, ok := planByCode(plans, st.Rate)
	if !ok || !s.planSellable(plan.PayMode) {
		st.Rate = ""
		return ratesStep(stepNoRate) // no usable rate: say so, keep dates and room
	}
	fact := factFor(st.Room)
	if fact.home() && freshRead(st.Room, s.Loc, hotelToday(s.Loc)) {
		// Another request is reading this home's channel calendars right now:
		// holding on the stored nights could take a night the channel just sold.
		return ratesStep(stepTryAgain)
	}
	quote, err := quoteStay(st.Q, st.Room, plan.ID)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if !quote.OK {
		return ratesStep(refusalStep(quote.Reason))
	}
	chosen, ok := chosenExtras(st.Q, extrasFromForm(v))
	if !ok {
		return ratesStep(stepExtraFull)
	}
	lines, _ := priceExtras(chosen, st.Q)
	quote = withExtras(quote, lines, s.Base)
	pay, _ := planPaymentFor(quote, plan, fact.Kind, st.Q.CheckIn, hotelToday(s.Loc))

	_, offerSlug, _ := offerForRate(plan.Code, hotelToday(s.Loc))
	h, err := holdRoom(st.Q, st.Room, plan.ID)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if h.Status != "held" {
		return ratesStep(refusalStep(h.Reason))
	}
	_, _, secret, full, err := createBooking(bookingIn{Source: "direct", Q: st.Q, RoomTypeID: st.Room, Plan: plan,
		HoldID: h.HoldID, UnitID: h.UnitID, Extras: chosen, Quote: quote, Pay: pay, Origin: origin, Offer: offerSlug})
	if err != nil {
		_ = releaseRoomHold(h.HoldID)
		return formError(http.StatusServiceUnavailable)
	}
	if full {
		_ = releaseRoomHold(h.HoldID)
		return ratesStep(stepExtraFull)
	}
	return see303(pathDetails, stepState{Token: signCode(key, kindBooking, secret)}.query())
}

// refusalStep is the step of the rates page for a refused stay: a stay rule
// has its own sentence, everything else is "taken".
func refusalStep(reason string) string {
	if ruleReasons[reason] {
		return stepRule
	}
	return stepTaken
}

// chosenExtras returns the offered extras among ids, each once. ok is false
// when an id is not offered any more or has none left.
func chosenExtras(q stayQuery, ids []int64) ([]extra, bool) {
	if len(ids) == 0 {
		return nil, true
	}
	offered, err := listExtras(q)
	if err != nil {
		return nil, false
	}
	byID := make(map[int64]extra, len(offered))
	for _, e := range offered {
		byID[e.ID] = e
	}
	var out []extra
	for _, id := range ids {
		e, ok := byID[id]
		if !ok || e.Left == 0 {
			return nil, false
		}
		out = append(out, e)
	}
	return out, true
}
