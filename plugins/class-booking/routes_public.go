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
	return h(r), true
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
	sess, cookies, err := currentSession(r.Cookies[sessionCookieName])
	if err != nil {
		logStep("session", err)
		return refuse(plain(http.StatusServiceUnavailable, "try again later"))
	}
	if sess == nil {
		q := url.Values{}
		if next := cleanNext(back); next != "" {
			q.Set("next", next)
		}
		return refuse(see303("/signin", q))
	}
	if !ctEq(v.Get("csrf"), sess.CSRF) {
		return refuse(plain(http.StatusForbidden, "Forbidden"))
	}
	return v, sess, cookies, nil
}
