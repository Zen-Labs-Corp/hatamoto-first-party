package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
	"hatamoto.dev/sdk"
)

const (
	holdTries       = 3 // candidates tried when a race is lost
	maxAddressRunes = 300
	maxNotesRunes   = 500
)

// holdQuery is the query a redirect back to the slots page carries: the chosen
// services, person and day, and the step that says what happened.
func holdQuery(services []string, staff, date, step string) url.Values {
	q := url.Values{}
	if len(services) > 0 {
		q.Set(qService, strings.Join(services, ","))
	}
	if staff != "" {
		q.Set(qStaff, staff)
	}
	if _, ok := parseDate(date); ok {
		q.Set(qDate, date)
	}
	if step != "" {
		q.Set(qStep, step)
	}
	return q
}

// formServices is the chosen service ids: 1 to 4 distinct valid ids from the
// repeatable field service. ok is false for none, more than four or a bad id.
func formServices(v url.Values) (ids []string, ok bool) {
	seen := map[string]bool{}
	for _, raw := range v[qService] {
		id := strings.TrimSpace(raw)
		if !serviceIDPattern.MatchString(id) {
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, len(ids) >= 1 && len(ids) <= maxServices
}

// serveHold is POST /book/hold: the client picked a time. It holds the cells
// of the visit for the hold time and sends the client to the details step. A
// failure that is the client's business is a 303 back to the slots page with
// a step; anything else is a bare 503.
func serveHold(r sdk.HTTPRequest) sdk.HTTPResponse {
	origin := siteOrigin()
	if origin == "" {
		return formError(http.StatusServiceUnavailable) // the site address is not known: closed, not guessed
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	services, servicesOK := formServices(v)
	staffText, date := formValue(v, qStaff), formValue(v, qDate)
	postcode := "" // set for a visit at the customer's address: kept on the way back
	askedVideo := formValue(v, qMode) == modeVideo
	back := func(step string) sdk.HTTPResponse {
		q := holdQuery(services, staffText, date, step)
		if postcode != "" {
			q.Set(qPostcode, postcode)
		}
		if askedVideo {
			q.Set(qMode, modeVideo)
		}
		return see303(pathSlots, q)
	}
	if !servicesOK {
		return see303(pathSlots, holdQuery(nil, staffText, date, ""))
	}
	if v.Get("website") != "" { // a bot: no signal
		return back(stepTaken)
	}
	key, err := hmacSecret()
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if !tokenFresh(key, v.Get("ft")) {
		return back(stepExpired)
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	windowText := formValue(v, "window") // set by a visit at the customer's address
	var start time.Time
	var visitDay time.Time // the date of that visit, a UTC midnight
	if windowText != "" {
		d, ok := parseDate(formValue(v, qDate))
		if !ok {
			return back(stepTaken)
		}
		visitDay = d
		start = localMidnight(d, set.Loc).UTC()
	} else {
		var err error
		start, err = time.Parse(time.RFC3339, formValue(v, "start"))
		if err != nil || start.Unix()%300 != 0 {
			return back(stepTaken)
		}
		start = start.UTC()
	}
	var staffID int64
	if staffText != "" {
		var found bool
		if staffID, found = resolveStaff(staffText); !found {
			staffText = ""
			return back(stepGone)
		}
	}

	day := time.Date(start.In(set.Loc).Year(), start.In(set.Loc).Month(), start.In(set.Loc).Day(), 0, 0, 0, 0, set.Loc)
	avail, err := readAvailability(services, staffID, day, day.AddDate(0, 0, 2), 0)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if !avail.complete(len(services)) {
		return back(stepGone)
	}
	for _, s := range avail.Services {
		if !s.Active {
			return back(stepGone)
		}
	}
	if !onlineBookable(avail.Services) {
		return back(stepCall)
	}
	customer := false
	for _, s := range avail.Services {
		customer = customer || s.Location == locCustomer
	}
	if customer != (windowText != "") || customer && len(services) > 1 {
		return back(stepGone) // a start for a visit at the address, or a window for one at the business
	}
	mode, modeOK := holdMode(avail.Services, formValue(v, qMode))
	if !modeOK {
		return back(stepGone)
	}
	in := avail.input(set, staffID, mode)
	var candidates []slots.Slot
	var visit *holdVisitData
	tries := holdTries
	if customer {
		var step string
		if candidates, visit, step = windowVisit(v, set, in, avail.Services[0], windowText, visitDay); step != "" {
			return back(step)
		}
		postcode = visit.Postcode
		tries = holdTries + len(avail.People)
	} else {
		candidates = slots.At(in, start)
	}
	if len(candidates) == 0 {
		return back(stepTaken)
	}
	for i, slot := range candidates {
		if i == tries {
			break
		}
		secret, err := newCode()
		if err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		out, err := holdVisit(slot, secret, v.Get("ft"), set.HoldMinutes, visit, mode)
		switch {
		case isFormTokenUsed(err):
			return back(stepUsed) // one hold per page view
		case isLostRace(err):
			continue
		case err != nil:
			return formError(http.StatusServiceUnavailable)
		case out.Busy:
			return back(stepBusy)
		case out.ID == nil:
			return formError(http.StatusServiceUnavailable)
		}
		return see303(pathDetails, url.Values{qToken: {signCode(key, kindHold, secret)}})
	}
	return back(stepTaken)
}

// windowVisit reads the visit of a post for a visit at the customer's
// address: the window index, the postcode (checked against the areas again,
// the page is not trusted) and the address. It returns the candidates of the
// window and the data the hold carries, or the step to go back to.
func windowVisit(v url.Values, set settings, in slots.Input, svc availService, windowText string, day time.Time) ([]slots.Slot, *holdVisitData, string) {
	ws := engineWindows(windowsOrDefault(svc.Windows))
	idx, err := strconv.Atoi(windowText)
	if err != nil || idx < 0 || idx >= len(ws) {
		return nil, nil, stepGone
	}
	cov := checkCoverage(set, v.Get(qPostcode))
	if cov.Clean == "" || !cov.OK {
		return nil, nil, stepOutside
	}
	address, notes := oneLine(v.Get("address")), oneLine(v.Get("access_notes"))
	if n := utf8.RuneCountInString(address); n < 5 || n > maxAddressRunes || utf8.RuneCountInString(notes) > maxNotesRunes {
		return nil, nil, stepAddress
	}
	ws0, we := ws[idx].Bounds(day, set.Loc)
	visit := &holdVisitData{Postcode: cov.Clean, Address: address, AccessNotes: notes, WindowStart: utcText(ws0), WindowEnd: utcText(we)}
	return windowCandidates(in, ws[idx], day), visit, ""
}
