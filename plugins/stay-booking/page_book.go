package main

import (
	"errors"
	"strconv"
	"strings"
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
	if st.Room != "" && st.Q.CheckIn == "" {
		if factFor(st.Room).home() {
			return pageCalendar(p, s, st, today)
		}
		if st.Arrive != "" { // a hotel room has no calendar step: as before 0.2
			return searchForm(p, stepState{}, today, problemMessage("dates", limit))
		}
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
	title := "Find a room"
	if allHomes() {
		title = "Find a home"
	}
	c := map[string]any{"title": title, "checkin": in, "checkout": out, "today": today,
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
	rooms, bookable, allHomes := []map[string]any{}, false, true
	for _, a := range avail {
		f, ok := facts[a.RoomTypeID]
		if !ok {
			continue
		}
		card := map[string]any{"name": f.Name, "facts": f.Facts, "available": a.Available}
		if f.home() {
			card["select_label"] = "Select this " + nounsOf(f.Kind).Room
		} else {
			allHomes = false
		}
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
			if f.home() && a.Reason == "capacity" {
				card["reason_text"] = "Too many guests for this " + nounsOf(f.Kind).Room + "."
			}
			if t := ruleText(a.Reason, a.Rule, a.Kind, st.Q, today); t != "" {
				card["reason_text"] = t
			}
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
	title := "Choose your room"
	if allHomes && len(rooms) > 0 {
		title = "Choose your " + nounsOf(kindHome).Room
	}
	c := map[string]any{"title": title, "summary": summaryLine(st.Q), "change_href": back,
		"note": note, "rooms": rooms}
	if t := offerTitle(st.Rate, today); t != "" {
		c["offer"] = t
	}
	return placeBlock(p, "stay_results", c)
}

// ruleReasons are the refusals that name a stay rule (arrival and departure
// weekday, length, gap) and have a sentence of their own.
var ruleReasons = map[string]bool{"arrival_day": true, "departure_day": true, "min_stay": true, "max_stay": true, "gap": true}

var weekdayNames = [7]string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// dayList writes a weekday mask as "Friday and Monday" (Monday first): "A", "A and B", "A, B and C".
func dayList(mask int) string {
	var names []string
	for i, n := range weekdayNames {
		if mask&(1<<i) != 0 {
			names = append(names, n)
		}
	}
	switch len(names) {
	case 0:
		return "no day"
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

var numberWords = [...]string{"no", "one", "two", "three"}

// ruleText is the sentence a guest reads for a refusal by a stay rule, "" for
// every other reason. A room keeps the 0.2.1 text of min_stay (reasonText);
// kind is the stay_kind of the room type, today the hotel's date.
func ruleText(reason string, r *ruleInfo, kind string, q stayQuery, today string) string {
	what := "room"
	if kind == kindHome {
		what = "home"
	}
	if r == nil {
		return ""
	}
	switch reason {
	case "arrival_day":
		return "This " + what + " takes arrivals on " + dayList(r.Days) + "."
	case "departure_day":
		return "This " + what + " takes departures on " + dayList(r.Days) + "."
	case "min_stay":
		if kind != kindHome {
			return ""
		}
		return "Stays here are at least " + nightsLabel(r.Nights) + "."
	case "max_stay":
		return "Stays here are at most " + nightsLabel(r.Nights) + "."
	case "gap":
		return gapText(r, q, today)
	}
	return ""
}

// dayDiff is the nights from a to b.
func dayDiff(a, b string) int {
	x, err1 := time.Parse(dateLayout, a)
	y, err2 := time.Parse(dateLayout, b)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(y.Sub(x).Hours() / 24)
}

// stayRange writes a stay as "14–18 Feb" or "28 Feb–3 Mar".
func stayRange(in, out string) string {
	a, err1 := time.Parse(dateLayout, in)
	b, err2 := time.Parse(dateLayout, out)
	if err1 != nil || err2 != nil {
		return in + "–" + out
	}
	if a.Month() == b.Month() && a.Year() == b.Year() {
		return strconv.Itoa(a.Day()) + "–" + b.Format("2 Jan")
	}
	return a.Format("2 Jan") + "–" + b.Format("2 Jan")
}

// gapText names the gap and offers up to two stays that leave the turnover:
// the stay shortened on the tight side(s), and, when only one side is tight,
// the same length moved away from it. Nothing before today is offered.
func gapText(r *ruleInfo, q stayQuery, today string) string {
	t := r.Turnover
	in, out := q.CheckIn, q.CheckOut
	tight := t // nights left on the tighter side
	missBefore, missAfter := 0, 0
	if r.GapBefore != "" {
		g := dayDiff(r.GapBefore, q.CheckIn) - 1
		missBefore, tight = max(t-g, 0), min(tight, g)
	}
	if r.GapAfter != "" {
		g := dayDiff(q.CheckOut, r.GapAfter)
		missAfter, tight = max(t-g, 0), min(tight, g)
	}
	text := "These dates leave "
	switch {
	case tight <= 0:
		text += "no night between stays"
	default:
		text += "a " + numberWords[min(tight, len(numberWords)-1)] + "-night gap"
	}
	var alts []string
	if s, e := addDays(in, missBefore), addDays(out, -missAfter); dayDiff(s, e) >= 1 && s >= today {
		alts = append(alts, stayRange(s, e))
	}
	switch {
	case missBefore > 0 && r.GapAfter == "":
		if s := addDays(in, missBefore); s >= today {
			alts = append(alts, stayRange(s, addDays(out, missBefore)))
		}
	case missAfter > 0 && r.GapBefore == "":
		if s := addDays(in, -missAfter); s >= today {
			alts = append(alts, stayRange(s, addDays(out, -missAfter)))
		}
	}
	switch len(alts) {
	case 0:
		return text + "."
	case 1:
		return text + ": choose " + alts[0] + "."
	}
	return text + ": choose " + alts[0] + " or " + alts[1] + "."
}

// nouns are the words of a stay kind. The hotel values are the 0.2.1 literals.
type nouns struct{ Room, Rooms, AtPlace string }

// nounsOf is the wording of a stay kind: a whole home says home and "on arrival".
func nounsOf(kind string) nouns {
	if kind == kindHome {
		return nouns{"home", "homes", "on arrival"}
	}
	return nouns{"room", "rooms", "at the hotel"}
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
