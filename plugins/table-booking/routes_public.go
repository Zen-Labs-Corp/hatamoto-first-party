package main

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// Page paths of the guest flow.
const (
	pathReserve   = "/reserve"
	pathDetails   = "/reserve/details"
	pathConfirmed = "/reserve/confirmed"
	pathManage    = "/my-reservation"
	pathEnquire   = "/enquire"

	// The gift card pages.
	pathGiftCards   = "/gift-cards"
	pathGiftThanks  = "/gift-cards/thanks"
	pathGiftBalance = "/gift-cards/balance"
	pathGiftCard    = "/gift-card"
)

// afterConfirm runs once a booking is confirmed; the mail part delivers the
// confirmation mail now instead of waiting for the cron.
var afterConfirm = deliverBooking(mailConfirm)

func init() {
	publicRoute("GET /slots", serveSlots)
	publicRoute("POST /book/hold", serveHold)
	publicRoute("POST /book/details", serveDetails)
}

// queryValue is the first value of a query key.
func queryValue(r sdk.HTTPRequest, k string) string {
	if v := r.Query[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// flowParams are the search keys the flow carries from page to page: the day,
// the party, an area code and a service id. Each is validated; one that is
// not valid is dropped.
type flowParams struct {
	Date    civilDate
	HasDate bool
	Party   int
	Time    string // HH:MM, only for the enquiry link
	Area    string
	Service int64
}

func readFlow(get func(string) string) flowParams {
	var f flowParams
	f.Date, f.HasDate = parseDate(get("date"))
	if n, err := strconv.Atoi(get("party")); err == nil && n >= 1 && n <= 1000 {
		f.Party = n
	}
	if _, ok := minutes(get("time")); ok {
		f.Time = get("time")
	}
	if a := get("area"); areaCodeRe.MatchString(a) {
		f.Area = a
	}
	if n, err := strconv.ParseInt(get("service"), 10, 64); err == nil && validID(n) {
		f.Service = n
	}
	return f
}

// values is the query of the flow: only what is set.
func (f flowParams) values() url.Values {
	q := url.Values{}
	if f.HasDate {
		q.Set("date", f.Date.String())
	}
	if f.Party > 0 {
		q.Set("party", strconv.Itoa(f.Party))
	}
	if f.Area != "" {
		q.Set("area", f.Area)
	}
	return q
}

// back is the redirect to the search page with a step message.
func (f flowParams) back(step string) sdk.HTTPResponse {
	q := f.values()
	if step != "" {
		q.Set("step", step)
	}
	return see303(pathReserve, q)
}

// enquire is the redirect to the enquiry page, prefilled.
func (f flowParams) enquire() sdk.HTTPResponse {
	q := url.Values{}
	if f.HasDate {
		q.Set("date", f.Date.String())
	}
	if f.Time != "" {
		q.Set("time", f.Time)
	}
	if f.Party > 0 {
		q.Set("party", strconv.Itoa(f.Party))
	}
	return see303(pathEnquire, q)
}

// serveSlots is GET /slots, the target of the search form: it checks the
// search and sends the guest to the times page, or to the enquiry page when
// the party is above the online limit.
func serveSlots(r sdk.HTTPRequest) sdk.HTTPResponse {
	f := readFlow(func(k string) string { return queryValue(r, k) })
	if !f.HasDate || f.Party < 1 {
		return f.back("invalid")
	}
	s, err := readEngineSettings()
	if err != nil {
		return f.back("error")
	}
	if f.Party > s.PartyMax {
		return f.enquire()
	}
	return f.back("")
}

// serveHold is POST /book/hold: one time of the list was chosen.
func serveHold(r sdk.HTTPRequest) sdk.HTTPResponse {
	origin := siteOrigin()
	if origin == "" {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	f := readFlow(v.Get)
	// An experience decides the service itself; only its code is read, never
	// an amount, price, rule or option.
	exp := v.Get("exp")
	if exp != "" && !experienceCodeRe.MatchString(exp) {
		return f.back("invalid")
	}
	// Back to the same page, keeping the experience in view.
	back := f.back
	if exp != "" {
		back = func(step string) sdk.HTTPResponse {
			q := f.values()
			q.Set("exp", exp)
			if step != "" {
				q.Set("step", step)
			}
			return see303(pathReserve, q)
		}
	}
	if !f.HasDate || f.Party < 1 || (exp == "" && f.Service < 1) || f.Time == "" {
		return back("invalid")
	}
	// A filled honeypot, a token that is stale, forged or used before all
	// come back to the search with no message.
	if v.Get("website") != "" {
		return back("")
	}
	key, err := hmacKey()
	if err != nil {
		return back("error")
	}
	if !tokenFresh(key, v.Get("ft")) {
		return back("")
	}
	if first, err := consumeFormToken(v.Get("ft")); err != nil {
		return back("error")
	} else if !first {
		return back("")
	}
	s, err := readEngineSettings()
	if err != nil {
		return back("error")
	}
	if f.Party > s.PartyMax {
		return f.enquire()
	}
	res, err := hold(holdRequest{Date: f.Date.String(), Time: f.Time, Party: f.Party, Area: f.Area, ServiceID: f.Service, Exp: exp})
	switch {
	case err != nil:
		logStep("hold", err)
		return back("error")
	case res.Status == "held":
		return see303(pathDetails, url.Values{"t": {res.Secret}})
	case res.Status == "unavailable":
		return back("taken")
	case res.Status == "busy":
		return back("busy")
	}
	return back("invalid")
}

// flow is the search a booking was made from, for the way back.
func (b bookingView) flow(loc *time.Location) flowParams {
	return flowParams{Date: dateOf(b.Starts().In(loc)), HasDate: true, Party: b.Party}
}

// serveDetails is POST /book/details: the guest gives their details and the
// held booking is confirmed.
func serveDetails(r sdk.HTTPRequest) sdk.HTTPResponse {
	origin := siteOrigin()
	if origin == "" {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	t := v.Get("t")
	b, ok := bookingByToken(t, "manage")
	if !ok {
		return flowParams{}.back("lapsed")
	}
	s, err := readEngineSettings()
	if err != nil {
		return see303(pathDetails, url.Values{"t": {t}, "step": {"error"}})
	}
	f := b.flow(s.Loc)
	switch b.Status {
	case "confirmed":
		return see303(pathConfirmed, url.Values{"t": {t}})
	case "held":
	default:
		return f.back("lapsed")
	}
	g, bad := guestFrom(v, b.ConfirmText)
	if bad != "" {
		return see303(pathDetails, url.Values{"t": {t}, "step": {bad}})
	}
	var counts []optCount
	if b.ExperienceCode != "" {
		x, ok := loadExperience(b.ExperienceCode, s)
		if !ok {
			return see303(pathDetails, url.Values{"t": {t}, "step": {"error"}})
		}
		b.ExpConfirmText = x.ConfirmText
		if x.ConfirmText != "" && v.Get("confirm_exp") != "1" {
			return see303(pathDetails, url.Values{"t": {t}, "step": {"tick"}})
		}
		if b.PayKind == "prepaid" && len(x.Options) > 0 {
			c, code := qtyFrom(v, x, b.Party)
			if code == "" {
				if _, _, ok := expPlanQty(x, c, b.Starts(), b.Party, s); !ok {
					code = "qty"
				}
			}
			if code != "" {
				return see303(pathDetails, url.Values{"t": {t}, "step": {code}})
			}
			counts = c
		}
	}
	if b.Pays() {
		return saveForPayment(b, t, g, f, counts)
	}
	out, err := confirm(b, t, g)
	if err != nil {
		logStep("confirm", err)
		return see303(pathDetails, url.Values{"t": {t}, "step": {"error"}})
	}
	switch out {
	case "confirmed", "confirmed_no_note":
		afterConfirm(b.ID)
		q := url.Values{"t": {t}}
		if out == "confirmed_no_note" {
			q.Set("step", "nonote")
		}
		return see303(pathConfirmed, q)
	case "duplicate":
		return see303(pathConfirmed, url.Values{"t": {t}})
	case "limit":
		return see303(pathDetails, url.Values{"t": {t}, "step": {"limit"}})
	}
	return f.back("lapsed")
}

// saveForPayment keeps the details of a booking that owes a payment and sends
// the guest to the pay step. Nothing is confirmed here: the payment is. The
// per-email limit is checked first, so no money is asked for a booking that
// could not be confirmed.
func saveForPayment(b *bookingView, t string, g guestIn, f flowParams, counts []optCount) sdk.HTTPResponse {
	back := func(step string) sdk.HTTPResponse { return see303(pathDetails, url.Values{"t": {t}, "step": {step}}) }
	limit, err := emailLimitReached(b.ID, g.Email)
	if err != nil {
		logStep("confirm", err)
		return back("error")
	}
	if limit {
		return back("limit")
	}
	tok, diet, noteKept := sealDetails(b.ID, t, g.Notes)
	saved, err := saveDetailsQty(b.ID, g, b.ticked(), tok, diet, counts)
	if err != nil {
		logStep("save details", err)
		return back("error")
	}
	if !saved {
		return f.back("lapsed")
	}
	if !noteKept {
		return back("nonote")
	}
	return back("pay")
}
