package main

import (
	"net/http"
	"net/url"
	"strconv"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /enquire", serveEnquire) }

// enquireBack is the redirect to the form with a step message. It keeps the safe
// prefill (date, time, party, a well-formed space slug) and never the free text.
func enquireBack(v url.Values, step string) sdk.HTTPResponse {
	f := readFlow(v.Get)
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
	if sp := v.Get("space"); spaceSlugRe.MatchString(sp) {
		q.Set("space", sp)
	}
	if step != "" {
		q.Set("step", step)
	}
	return see303(pathEnquire, q)
}

// serveEnquire is POST /enquire: a private-space or large-party request. The
// guard order is serveHold's: origin and form, honeypot (looks sent, nothing is
// stored), one-use token, then validation, the row and the two mails.
func serveEnquire(r sdk.HTTPRequest) sdk.HTTPResponse {
	origin := siteOrigin()
	if origin == "" {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	if v.Get("website") != "" {
		return see303(pathEnquireSent, nil)
	}
	key, err := hmacKey()
	if err != nil {
		return enquireBack(v, "error")
	}
	if !tokenFresh(key, v.Get("ft")) {
		return enquireBack(v, "")
	}
	if first, err := consumeFormToken(v.Get("ft")); err != nil {
		return enquireBack(v, "error")
	} else if !first {
		return enquireBack(v, "")
	}
	s, err := readEngineSettings()
	if err != nil {
		return enquireBack(v, "error")
	}
	e, code := enquiryFrom(v, s)
	if code != "" {
		return enquireBack(v, code)
	}
	id, outcome, err := insertEnquiry(e)
	switch {
	case err != nil:
		logStep("enquiry", err)
		return enquireBack(v, "error")
	case outcome != "stored":
		return enquireBack(v, outcome)
	}
	owner := enquiryOwnerMail(e, s)
	guest := enquiryGuestMail(e, s)
	if err := dbExec(markMailedSQL, id, owner, guest); err != nil {
		logStep("enquiry_flags", err)
	}
	return see303(pathEnquireSent, nil)
}
