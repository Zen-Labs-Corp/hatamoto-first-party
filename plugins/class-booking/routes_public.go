package main

import (
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

// publicHandler answers one public route: a visitor or a signed-in customer,
// never a staff user (r.User is nil).
type publicHandler func(r sdk.HTTPRequest) sdk.HTTPResponse

// publicRoutes maps "METHOD pattern" (the manifest path) to its handler. Each
// route file registers its own from init().
var publicRoutes = map[string]publicHandler{}

func publicRoute(key string, h publicHandler) { publicRoutes[key] = h }

// servePublic answers a public route. It returns false for any other route.
func servePublic(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet // core mounts GET routes, which also match HEAD
	}
	h, ok := publicRoutes[method+" "+r.Pattern]
	if !ok {
		return sdk.HTTPResponse{}, false
	}
	siteIdentity = false
	res := h(r)
	if siteIdentity {
		res = privateNoStore(res)
	}
	return res, true
}

// signinRedirect sends a visitor without a customer to sign in and back to
// back (when it is a place a sign-in may return to). Own mode is this
// plugin's page and its next key; site mode is the provider's page and its
// from key.
func signinRedirect(s settings, back string) sdk.HTTPResponse {
	q := url.Values{}
	key := "next"
	if s.siteSignin() {
		key = "from"
	}
	if to := cleanNext(back); to != "" {
		q.Set(key, to)
	}
	return see303("/signin", q)
}

// publicSettings loads the settings of a public route. A failure is the answer
// to give: the mode is not known, so nothing may run.
func publicSettings(step string) (settings, *sdk.HTTPResponse) {
	s, err := loadSettings()
	if err != nil {
		logStep(step+" settings", err)
		res := plain(http.StatusServiceUnavailable, "try again later")
		return s, &res
	}
	return s, nil
}

// notSiteMode answers the routes of this plugin's own sign-in: 404 in site
// mode, nil in own mode.
func notSiteMode(step string) *sdk.HTTPResponse {
	s, refuse := publicSettings(step)
	if refuse != nil {
		return refuse
	}
	if s.siteSignin() {
		res := plain(http.StatusNotFound, "not found")
		return &res
	}
	return nil
}

// privateNoStore marks an answer that carries a token or a session as not to
// be stored by any cache.
func privateNoStore(res sdk.HTTPResponse) sdk.HTTPResponse {
	h := make(map[string]string, len(res.Headers)+1)
	for k, v := range res.Headers {
		h[k] = v
	}
	h["Cache-Control"] = "private, no-store"
	res.Headers = h
	return res
}

// customerForm reads the post of a signed-in customer: the form rules (type,
// size, Origin), a live session and its csrf value. Without a session the
// answer sends the visitor to sign in and back to the page they came from
// (back, when it is a place a sign-in may return to). The cookies are those
// of a session that slid: the caller sets them on its answer.
func customerForm(r sdk.HTTPRequest, back string) (url.Values, *customerSession, []sdk.SetCookie, *sdk.HTTPResponse) {
	refuse := func(res sdk.HTTPResponse) (url.Values, *customerSession, []sdk.SetCookie, *sdk.HTTPResponse) {
		return nil, nil, nil, &res
	}
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return refuse(plain(status, http.StatusText(status)))
	}
	s, res := publicSettings("form")
	if res != nil {
		return refuse(*res)
	}
	sess, cookies, err := currentCustomer(r.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("session", err)
		return refuse(plain(http.StatusServiceUnavailable, "try again later"))
	}
	if sess == nil {
		return refuse(signinRedirect(s, back))
	}
	if !ctEq(v.Get("csrf"), sess.CSRF) {
		return refuse(plain(http.StatusForbidden, "Forbidden"))
	}
	return v, sess, cookies, nil
}
