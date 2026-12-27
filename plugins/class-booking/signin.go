package main

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	publicRoute("POST /signin", serveSignin)
	publicRoute("GET /s/{token}", serveLink)
	publicRoute("POST /verify", serveVerify)
	publicRoute("POST /signout", serveSignout)
}

var errNoOrigin = errors.New("site address unknown")

// signinMinAge is how long a visitor needs to fill in the sign-in form; a
// faster post is a script.
const signinMinAge = 2 * time.Second

// serveSignin answers POST /signin with the same 303 to /signin?step=sent for
// every address, so the answer says nothing about who has an account. The
// order is: form rules and Origin, honeypot, time token, address, settings,
// caps, link, mail.
func serveSignin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if res := notSiteMode("signin"); res != nil {
		return *res
	}
	origin := siteOrigin()
	v, status := parseForm(r, origin)
	if status != 0 {
		return plain(status, http.StatusText(status))
	}
	sent := see303("/signin", url.Values{"step": {"sent"}})
	next := cleanNext(formValue(v, "next"))
	if v.Get("website") != "" {
		return sent
	}
	key, err := signingKey()
	if err != nil {
		logStep("signin key", err)
		return sent
	}
	if !tokenFresh(key, v.Get("ft"), signinMinAge) {
		q := url.Values{}
		if next != "" {
			q.Set("next", next)
		}
		return see303("/signin", q)
	}
	email, ok := normEmail(v.Get("email"))
	if !ok {
		return sent
	}
	st, err := loadSettings()
	if err != nil {
		logStep("signin settings", err)
		return sent
	}
	if origin == "" {
		logStep("signin site url", errNoOrigin)
		return sent
	}
	if !signinAllowed(email, st.SigninLinksPerHour) {
		return sent
	}
	raw, err := requestLink(email, next, st.SigninLinkMinutes)
	if err != nil {
		logStep("signin link", err)
		return sent
	}
	link := origin + "/p/class-booking/s/" + raw
	if next != "" {
		link += "?next=" + url.QueryEscape(next)
	}
	subject, text := composeMail("signin_link", mailFacts{
		Studio: st.StudioName, Sign: st.signName(), Minutes: strconv.Itoa(st.SigninLinkMinutes),
		Links: [][2]string{{"Sign in", link}},
	}, loadTemplates()["signin_link"])
	if err := sendMail(email, subject, text); err != nil {
		logStep("signin mail", err)
	}
	return sent
}

// serveLink answers GET /s/{token}, the link of the mail. It makes no host
// call and never consumes the token: mail scanners that open links must not
// burn it. It moves the token to the sign-in page, which shows the Continue
// form that posts to /verify.
func serveLink(r sdk.HTTPRequest) sdk.HTTPResponse {
	if res := notSiteMode("link"); res != nil {
		return *res
	}
	tok := r.PathValues["token"]
	if !validTokenShape(tok) {
		return see303("/signin", nil)
	}
	q := url.Values{"t": {tok}}
	if v := r.Query["next"]; len(v) > 0 {
		if next := cleanNext(v[0]); next != "" {
			q.Set("next", next)
		}
	}
	return see303("/signin", q)
}

// serveVerify answers POST /verify, the only route that consumes a link.
// There is no session yet, so the form carries a time token instead of a
// csrf value (a forged post can only sign a visitor in to the forger's own
// account). Every failure is the same 303 to the sign-in page.
func serveVerify(r sdk.HTTPRequest) sdk.HTTPResponse {
	if res := notSiteMode("verify"); res != nil {
		return *res
	}
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return plain(status, http.StatusText(status))
	}
	back := see303("/signin", nil)
	key, err := signingKey()
	if err != nil {
		logStep("verify key", err)
		return back
	}
	tok := v.Get("t")
	if !tokenFresh(key, v.Get("ft"), 0) || !validTokenShape(tok) {
		return back
	}
	session, next, ok, err := verifyLink(tok)
	if err != nil {
		logStep("verify link", err)
		return back
	}
	if !ok {
		return back
	}
	to := cleanNext(next)
	if to == "" {
		to = "/account"
	}
	return privateNoStore(seePath(to, sessionCookie(session)))
}

// seePath is see303 to a path that may carry a query, as cleanNext allows.
func seePath(to string, cookies ...sdk.SetCookie) sdk.HTTPResponse {
	path, query, _ := strings.Cut(to, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		return see303("/account", nil, cookies...)
	}
	return see303(path, q, cookies...)
}

// serveSignout answers POST /signout: a live session needs its csrf value; a
// browser without one is just sent home with the cookie cleared.
func serveSignout(r sdk.HTTPRequest) sdk.HTTPResponse {
	if res := notSiteMode("signout"); res != nil {
		return *res
	}
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return plain(status, http.StatusText(status))
	}
	cookie := r.Cookies[sessionCookieName]
	sess, _, err := currentSession(cookie) // own mode only: site mode answered 404 above
	if err != nil {
		logStep("signout session", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if sess != nil {
		if !ctEq(v.Get("csrf"), sess.CSRF) {
			return plain(http.StatusForbidden, "Forbidden")
		}
		if err := endSession(cookie); err != nil {
			logStep("signout", err)
			return plain(http.StatusServiceUnavailable, "try again later")
		}
	}
	return see303("/", nil, clearSessionCookie())
}
