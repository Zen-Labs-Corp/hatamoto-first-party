package main

import (
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

// servePublic answers the public booking routes (contract section 7). It
// returns false for every route it does not own, so the inventory's own routes
// and the 404 stay in serve.
func servePublic(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	if r.Method == http.MethodPost && r.Pattern == routeHold {
		return serveHold(r), true
	}
	if r.Method == http.MethodPost && r.Pattern == routeDetails {
		return serveDetails(r), true
	}
	if r.Method == http.MethodPost && r.Pattern == routeWebhook {
		return serveStripeWebhook(r), true
	}
	if r.Method == http.MethodPost && r.Pattern == routePay {
		return servePay(r), true
	}
	if r.Method == http.MethodPost && r.Pattern == routeCancel {
		return serveCancel(r), true
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.Pattern == routeICS {
		return serveICS(r), true
	}
	return sdk.HTTPResponse{}, false
}

// siteOrigin is the origin guests reach the site at: the origin of the /book
// page's url (filled when the site address is set), else the origin the
// request names. Empty when neither is usable.
func siteOrigin(r sdk.HTTPRequest) string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": pathBook}, &e); err == nil {
		if o := originOf(e.URL); o != "" {
			return o
		}
	}
	return originOf(headerValue(r.Headers, "origin"))
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// formError is the plain-text answer to a post that breaks the form rules.
func formError(status int) sdk.HTTPResponse {
	return plain(status, http.StatusText(status))
}
