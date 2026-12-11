package main

import (
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

// servePublic answers the public booking routes (contract section 7). It
// returns false for every route it does not own, so the admin routes and the
// 404 stay in serve. A route whose handler is not written yet answers 404.
func servePublic(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case r.Method == http.MethodPost && r.Pattern == routeHold:
		return serveHold(r), true
	case r.Method == http.MethodPost && r.Pattern == routeDetails:
		return serveDetails(r), true
	case r.Method == http.MethodPost && r.Pattern == routeConfirm:
		return serveConfirm(r), true
	case r.Method == http.MethodPost && r.Pattern == routeMove:
		return serveMove(r), true
	case r.Method == http.MethodPost && r.Pattern == routeCancel:
		return serveCancelBooking(r), true
	case get && r.Pattern == routeICS:
		return serveICS(r), true
	}
	return sdk.HTTPResponse{}, false
}

func notFound() sdk.HTTPResponse { return plain(http.StatusNotFound, "not found") }

// Handlers that later todos fill in.
func serveHold(sdk.HTTPRequest) sdk.HTTPResponse          { return notFound() }
func serveDetails(sdk.HTTPRequest) sdk.HTTPResponse       { return notFound() }
func serveConfirm(sdk.HTTPRequest) sdk.HTTPResponse       { return notFound() }
func serveMove(sdk.HTTPRequest) sdk.HTTPResponse          { return notFound() }
func serveCancelBooking(sdk.HTTPRequest) sdk.HTTPResponse { return notFound() }
func serveICS(sdk.HTTPRequest) sdk.HTTPResponse           { return notFound() }

// siteOrigin is the origin clients reach the site at: the origin of the
// appointments page's url (filled when the site address is set), which the
// host provides. It is empty when that is not known. It is never read from the
// request: a header the sender controls must not decide which Origin a form
// post may carry nor where a link in a mail points.
func siteOrigin() string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": pathSlots}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
