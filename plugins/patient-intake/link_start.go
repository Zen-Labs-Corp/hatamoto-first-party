package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// serveLinkStart is GET /start?v=1&d=: it opens a booking link. A link that
// does not open, has expired or names a form that is not live gets the one
// friendly page; nothing says why, in the page, a header or the log. A good
// link finds or creates the response of the booking, mints a token for it and
// redirects to the form (or to the done page) with only that token.
func serveLinkStart(r sdk.HTTPRequest) sdk.HTTPResponse {
	s := loadSettings()
	at := now()
	refuse := func(code int) sdk.HTTPResponse {
		logLine("link refused")
		return friendlyPage(code, s)
	}
	failed := func(err error) sdk.HTTPResponse {
		logLine("link start failed code=" + hostCode(err))
		return friendlyPage(http.StatusServiceUnavailable, s)
	}
	keys, err := loadLinkKeys(at)
	if err != nil {
		return failed(err)
	}
	if keys.State != "ok" {
		return refuse(http.StatusBadRequest)
	}
	p, slot, res := readLink(first(r.Query["v"]), first(r.Query["d"]), []string{keys.Current, keys.Previous}, at)
	switch res {
	case linkOK:
	case linkExpired:
		return refuse(http.StatusGone)
	default:
		return refuse(http.StatusBadRequest)
	}
	f, err := liveForm(p.Form)
	if err != nil {
		return failed(err)
	}
	if f == nil {
		return refuse(http.StatusGone)
	}
	ek, err := emailKey(p.Email)
	if err != nil {
		return failed(err)
	}
	bk, err := birthKey(p.Birth)
	if err != nil {
		return failed(err)
	}
	tok, err := newToken()
	if err != nil {
		return failed(err)
	}
	_, status, err := openBookingResponse(linkStart{
		Form: f.Form, Version: f.FormVersion, Ref: p.Ref, Name: p.Name, Email: p.Email,
		EmailKey: ek, BirthKey: bk, NameNorm: normName(p.Name), Staff: p.Staff,
		At: p.At, TokHash: tokenHash(tok), Now: at,
	})
	if err != nil {
		return failed(err)
	}
	if slot == 0 {
		markLinkOpened(p.Form)
	}
	if status == "started" {
		return see303(pathIntake, intakeQuery(tok, "", 0, ""))
	}
	return see303(pathDone, intakeQuery(tok, "", 0, ""))
}
