package main

import (
	"errors"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// pageBook is /book: the search form, the rooms that fit a search, or (with a
// room) the rate step. Every query key is validated by stateFromQuery; a bad
// one shows the search form with a fixed message.
func pageBook(p sdk.PageContext, s flowSettings) sdk.PageContext {
	today := hotelToday(s.Loc)
	limit := newNightLimit(s.Base)
	st, problem := stateFromQuery(p.Query, today, limit)
	if problem != "" {
		return searchForm(p, stepState{}, today, problemMessage(problem, limit))
	}
	if st.Q.CheckIn == "" {
		return searchForm(p, st, today, "")
	}
	if st.Room != "" {
		return pageRates(p, s, st)
	}
	return pageResults(p, s, st, today)
}

var problemText = map[string]string{
	"dates":  "Please choose a check-in date from today and a stay of 1 to 30 nights.",
	"guests": "Please choose 1 to 8 adults and up to 6 children.",
	"room":   "That link does not work. Please search again.",
	"rate":   "That link does not work. Please search again.",
}

// problemMessage is the fixed text of a problem key. The dates text names the
// longest stay once the site allows more than 30 nights.
func problemMessage(problem string, limit *nightLimit) string {
	if n := limit.known(); problem == "dates" && n > maxSearchNights {
		return "Please choose a check-in date from today and a stay of 1 to " + strconv.Itoa(n) + " nights."
	}
	return problemText[problem]
}

// searchForm is the stay_search section. The dates start at today and
// tomorrow, the guests at two adults; a rate (offer link) is carried along.
func searchForm(p sdk.PageContext, st stepState, today, problem string) sdk.PageContext {
	in, out, adults, kids := st.Q.CheckIn, st.Q.CheckOut, st.Q.Adults, st.Q.Children
	if in == "" {
		in, out, adults, kids = today, addDays(today, 1), 2, 0
	}
	c := map[string]any{"title": "Find a room", "checkin": in, "checkout": out, "today": today,
		"adult_options": options(1, maxSearchAdults, adults), "child_options": options(0, maxSearchKids, kids)}
	if problem != "" {
		c["problem"] = problem
	}
	if st.Rate != "" {
		c["rate"] = st.Rate
		if t := offerTitle(st.Rate, today); t != "" {
			c["offer"] = t
		}
	}
	return placeBlock(p, "stay_search", c)
}

// options lists the numbers lo..hi for a select, the chosen one marked.
func options(lo, hi, chosen int) []map[string]any {
	var out []map[string]any
	for n := lo; n <= hi; n++ {
		out = append(out, map[string]any{"v": n, "sel": n == chosen})
	}
	return out
}

func addDays(day string, n int) string {
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		return day
	}
	return d.AddDate(0, 0, n).Format(dateLayout)
}

// shortDate writes 2027-06-16 as "16 Jun".
func shortDate(day string) string {
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		return day
	}
	return d.Format("2 Jan")
}

// reasonText is what a guest reads for a room that cannot be booked.
var reasonText = map[string]string{
	"sold_out":         "Not available for these dates.",
	"capacity":         "Too many guests for this room.",
	"closed":           "Not open for booking.",
	"closed_arrival":   "No arrivals on this date.",
	"closed_departure": "No departures on this date.",
	"min_stay":         "A longer stay is needed on these dates.",
	"no_price":         "No price for these dates.",
}

// stayHref is the /book link of a state, with the contract's keys only.
func stayHref(st stepState) string {
	if q := st.query().Encode(); q != "" {
		return pathBook + "?" + q
	}
	return pathBook
}

// pageResults lists the room types that fit the search, one availability call
// and one entity read.
func pageResults(p sdk.PageContext, s flowSettings, st stepState, today string) sdk.PageContext {
	var sellable func(int64) bool // nil with keys: every plan counts
	if !s.stripeReady() {
		plans, err := ratePlans()
		if err != nil {
			return notice(p, s, "error")
		}
		ok := map[int64]bool{}
		for _, pl := range plans {
			if s.planSellable(pl.PayMode) {
				ok[pl.ID] = true
			}
		}
		sellable = func(id int64) bool { return ok[id] }
	}
	avail, err := availRooms(st.Q, sellable)
	if errors.Is(err, errInvalidSearch) {
		return searchForm(p, stepState{}, today, problemMessage("dates", newNightLimit(s.Base)))
	}
	if err != nil {
		return notice(p, s, "error")
	}
	ids := make([]string, len(avail))
	for i, a := range avail {
		ids[i] = a.RoomTypeID
	}
	facts, err := roomFacts(ids)
	if err != nil {
		return notice(p, s, "error")
	}
	back := stayHref(stepState{Rate: st.Rate})
	hints := freeFromHints(st.Q, avail, facts)
	rooms, bookable := []map[string]any{}, false
	for _, a := range avail {
		f, ok := facts[a.RoomTypeID]
		if !ok {
			continue
		}
		card := map[string]any{"name": f.Name, "facts": f.Facts, "available": a.Available}
		if f.Photo != "" {
			card["photo"] = f.Photo
		}
		if a.Available {
			bookable = true
			card["from"] = "from " + formatWhole(a.FromTotal, a.Currency)
			if a.UnitsLeft <= 3 {
				card["left"] = strconv.Itoa(a.UnitsLeft) + " left"
			}
			card["href"] = stayHref(stepState{Q: st.Q, Room: a.RoomTypeID, Rate: st.Rate})
		} else {
			card["reason_text"] = reasonOr(a.Reason)
			if d, ok := hints[a.RoomTypeID]; ok {
				card["hint"] = "Free from " + shortDate(d) + "."
				card["hint_href"] = stayHref(stepState{Q: shiftStay(st.Q, d), Rate: st.Rate})
			}
		}
		rooms = append(rooms, card)
	}
	if !bookable && len(hints) == 0 {
		return noticeBack(p, s, "no_rooms", back)
	}
	note := "Prices for the whole stay, taxes included."
	if !s.Base.PricesIncludeTax {
		note = "Prices for the whole stay, plus tax."
	}
	c := map[string]any{"title": "Choose your room", "summary": summaryLine(st.Q), "change_href": back,
		"note": note, "rooms": rooms}
	if t := offerTitle(st.Rate, today); t != "" {
		c["offer"] = t
	}
	return placeBlock(p, "stay_results", c)
}

func reasonOr(reason string) string {
	if t, ok := reasonText[reason]; ok {
		return t
	}
	return "Not available."
}

// freeFromHints asks for the next free arrival of the shown rooms that are
// sold out or closed, and only then: nothing is asked when every room is free.
// A failing query gives no hint.
func freeFromHints(q stayQuery, avail []roomAvail, facts map[string]roomFact) map[string]string {
	var ids []string
	for _, a := range avail {
		if _, shown := facts[a.RoomTypeID]; shown && !a.Available && (a.Reason == "sold_out" || a.Reason == "closed") {
			ids = append(ids, a.RoomTypeID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	hints, err := freeFrom(ids, q)
	if err != nil {
		return nil
	}
	return hints
}

// shiftStay is the same stay length starting on arrive.
func shiftStay(q stayQuery, arrive string) stayQuery {
	n, _ := nights(q.CheckIn, q.CheckOut)
	q.CheckIn, q.CheckOut = arrive, addDays(arrive, len(n))
	return q
}

// summaryLine is "3 nights · 2 adults, 1 child".
func summaryLine(q stayQuery) string {
	n, _ := nights(q.CheckIn, q.CheckOut)
	out := nightsLabel(len(n)) + " · " + plural(q.Adults, "adult")
	if q.Children > 0 {
		out += ", " + plural(q.Children, "child")
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if word == "child" {
		word = "children"
	} else {
		word += "s"
	}
	return strconv.Itoa(n) + " " + word
}
