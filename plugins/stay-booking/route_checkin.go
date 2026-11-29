package main

import (
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The guest's two form routes. Every answer is a 303 to a check-in page (the
// state travels in the query: token, step, guest) or a fixed plain-text
// refusal; nothing a guest typed is echoed, logged or put in an error.

type checkinPost struct {
	S    checkinSettings
	V    *checkinView
	Form url.Values
	Tok  string
}

// tokenQuery is the query of a check-in page: the token only, and only when
// it has the token's shape.
func tokenQuery(tok string) url.Values {
	if !tokenRe.MatchString(tok) {
		return nil
	}
	return url.Values{qToken: {tok}}
}

func pageQuery(tok, step string, guest int) url.Values {
	q := url.Values{qToken: {tok}}
	if step != "" {
		q.Set(qStep, step)
	}
	if guest > 0 {
		q.Set(qGuest, strconv.Itoa(guest))
	}
	return q
}

// readCheckinPost applies the rules both routes share. A non-nil response is
// the answer; nothing was written. A link that does not open check-in goes
// back to the page, which says so.
func readCheckinPost(r sdk.HTTPRequest) (checkinPost, *sdk.HTTPResponse) {
	var p checkinPost
	reply := func(res sdk.HTTPResponse) (checkinPost, *sdk.HTTPResponse) { return p, &res }
	origin := siteOrigin()
	if origin == "" {
		return reply(formError(http.StatusServiceUnavailable)) // the site address is not known: closed, not guessed
	}
	form, status := parseForm(r, origin)
	if status != 0 {
		return reply(formError(status))
	}
	p.Form = form
	p.Tok = formValue(form, qToken)
	s, ok := loadCheckinSettings()
	if !ok {
		return reply(see303(pathCheckIn, tokenQuery(p.Tok)))
	}
	p.S = s
	v, found := checkinBySecretToken(p.Tok)
	if !found || !v.usable(hotelToday(s.Flow.Loc)) {
		return reply(see303(pathCheckIn, tokenQuery(p.Tok)))
	}
	p.V = v
	if v.C.Status == ckDone {
		return reply(see303(pathCheckInDone, pageQuery(p.Tok, "", 0)))
	}
	return p, nil
}

// serveCheckinStep is POST /checkin/step: the arrival step or one guest.
func serveCheckinStep(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readCheckinPost(r)
	if res != nil {
		return *res
	}
	switch formValue(p.Form, qStep) {
	case "arrival":
		return p.arrival()
	case "guest":
		return p.guest()
	}
	return see303(pathCheckIn, pageQuery(p.Tok, "", 0))
}

// afterArrival is the page that follows the arrival step.
func (p checkinPost) afterArrival() sdk.HTTPResponse {
	if _, ok := guestPreset(p.S); ok {
		return see303(pathCheckIn, pageQuery(p.Tok, "guest", 1))
	}
	return see303(pathCheckIn, pageQuery(p.Tok, "card", 0))
}

func (p checkinPost) arrival() sdk.HTTPResponse {
	arrival, plate, requests, ok := cleanArrival(formValue(p.Form, "arrival_time"),
		formValue(p.Form, "car_plate"), formValue(p.Form, "requests"))
	if !ok {
		return see303(pathCheckIn, pageQuery(p.Tok, "arrival_bad", 0))
	}
	if _, err := saveArrival(p.V.BookingID, p.S.Preset, arrival, plate, requests); err != nil {
		return see303(pathCheckIn, pageQuery(p.Tok, "", 0)) // not saved: the page asks again
	}
	checkinLog(p.V.BookingID, "arrival")
	return p.afterArrival()
}

// guestInput is one adult's page after the rules: plain fields, the sealed
// fields that were typed, and what is missing.
type guestInput struct {
	Basic          guestBasic
	Sealed         map[string]string
	MissingBasic   bool
	MissingSealed  bool // a required sealed field is empty
	TypedAnySealed bool
}

func (p checkinPost) readGuest(pr preset, g guestRow) guestInput {
	var in guestInput
	value := func(f presetField) string {
		v := plainText(formValue(p.Form, f.Key), false)
		v = capRunes(v, f.Max)
		if f.Type == "select" && !containsString(f.Options, v) {
			return ""
		}
		return v
	}
	in.Basic.Nationality = capRunes(plainText(formValue(p.Form, "nationality"), false), 56)
	asked := pr.fieldsFor(in.Basic.Nationality, p.S.DEForeignOnly)
	in.Sealed = map[string]string{}
	for _, f := range asked {
		v := value(f)
		switch {
		case !f.Sealed:
			switch f.Key {
			case "first_name":
				in.Basic.FirstName = v
			case "surname":
				in.Basic.Surname = v
			case "birth_date":
				if validBirthDate(v, hotelToday(p.S.Flow.Loc)) {
					in.Basic.BirthDate = v
				} else {
					v = ""
				}
			}
			if f.Required && v == "" {
				in.MissingBasic = true
			}
		case v != "":
			in.Sealed[f.Key] = v
			in.TypedAnySealed = true
		case f.Required:
			in.MissingSealed = true
		}
	}
	return in
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// validBirthDate accepts a real date after 1900 that is not in the future.
func validBirthDate(v, today string) bool {
	d, err := time.Parse(dateLayout, v)
	return err == nil && d.Year() >= 1900 && v <= today
}

// maskedHints keeps the last four characters of the fields that show a hint.
func maskedHints(pr preset, sealed map[string]string) map[string]string {
	out := map[string]string{}
	for _, f := range pr.Fields {
		if v := sealed[f.Key]; f.Masked && v != "" {
			out[f.Key] = maskTail(v)
		}
	}
	return out
}

func (p checkinPost) guest() sdk.HTTPResponse {
	pr, ok := guestPreset(p.S)
	if !ok {
		return see303(pathCheckIn, pageQuery(p.Tok, "card", 0))
	}
	n := guestPageNo(p.V, formValue(p.Form, qGuest))
	if n == 0 {
		return see303(pathCheckIn, pageQuery(p.Tok, "", 0)) // no write for a guest the booking does not have
	}
	g := p.V.guest(n)
	in := p.readGuest(pr, g)
	back := func(step string) sdk.HTTPResponse { return see303(pathCheckIn, pageQuery(p.Tok, step, n)) }
	deskLater := g.Masked["id"] == "desk" // the document goes to the desk, asked for once already
	keep := false
	switch {
	case in.MissingBasic:
		return back("guest_missing")
	case !in.TypedAnySealed && (g.HasSealed || deskLater):
		keep = true // nothing typed again: keep what is stored
	case in.MissingSealed && g.HasSealed:
		return back("guest_retype")
	case in.MissingSealed:
		return back("guest_missing")
	}
	var blob string
	masked := map[string]string{}
	complete := true
	step := ""
	if !keep {
		var err error
		if blob, err = sealGuest(p.V.BookingID, n, in.Sealed); err != nil {
			// Sealing is not available: keep the plain fields, drop the typed
			// document, and send the document to the desk.
			blob, keep, complete, step = "", g.HasSealed, g.HasSealed, "guest_later"
			masked["id"] = "desk"
		} else {
			masked = maskedHints(pr, in.Sealed)
		}
	} else {
		complete = g.HasSealed // a stored blob means every required field was typed once
	}
	if err := saveCheckinGuest(p.V.BookingID, n, in.Basic, blob, keep, masked, complete); err != nil {
		return back("guest")
	}
	checkinLog(p.V.BookingID, "guest")
	if step != "" {
		return back(step)
	}
	if n < p.V.Adults {
		return see303(pathCheckIn, pageQuery(p.Tok, "guest", n+1))
	}
	return see303(pathCheckIn, pageQuery(p.Tok, "card", 0))
}

// serveCheckinSign is POST /checkin/sign: the typed name and the tick.
func serveCheckinSign(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readCheckinPost(r)
	if res != nil {
		return *res
	}
	name := plainText(formValue(p.Form, "signed_name"), false)
	if l := utf8.RuneCountInString(name); l < 2 || l > 120 || formValue(p.Form, "agree") != "1" {
		return see303(pathCheckIn, pageQuery(p.Tok, "card_missing", 0))
	}
	if _, ok := guestPreset(p.S); ok {
		for n := 1; n <= p.V.Adults; n++ {
			if g := p.V.guest(n); !g.Complete && g.Masked["id"] != "desk" {
				return see303(pathCheckIn, pageQuery(p.Tok, "guest_missing", n))
			}
		}
	}
	changed, err := signCheckin(p.V.BookingID, name, now().UTC())
	if err != nil {
		return see303(pathCheckIn, pageQuery(p.Tok, "card", 0))
	}
	if changed {
		checkinLog(p.V.BookingID, "sign")
	}
	return see303(pathCheckInDone, pageQuery(p.Tok, "", 0))
}
