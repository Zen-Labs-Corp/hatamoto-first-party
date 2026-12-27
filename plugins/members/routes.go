package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnHTTP(serve) }

// serve answers the routes. It never returns a Go error and never puts host
// or database error text in a body. Core mounts GET routes, which also match
// HEAD, so the cases below see HEAD as GET.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	if resp, ok := signInGate(r); ok {
		return resp, nil
	}
	switch r.Method + " " + r.Pattern {
	case "POST /signup":
		return serveSignup(r), nil
	case "POST /signin":
		return serveSignin(r), nil
	case "GET /verify", "HEAD /verify":
		// GET only redirects; it never consumes a token (plan DEC-1).
		return serveVerifyGet(r), nil
	case "POST /verify":
		// The only route that consumes a sign-in token.
		return serveVerifyPost(r), nil
	case "GET /podcast.xml", "HEAD /podcast.xml":
		return servePodcastFeed(r), nil
	case "GET /podcast/{file}", "HEAD /podcast/{file}":
		return servePrivateFeed(r), nil
	case "POST /signout":
		return serveSignout(r), nil
	case "POST /save":
		return serveSave(r), nil
	case "POST /unsave":
		return serveUnsave(r), nil
	case "POST /complete":
		return serveComplete(r), nil
	case "POST /enrol":
		return serveEnrol(r), nil
	case "POST /withdraw":
		return serveWithdraw(r), nil
	case "POST /prefs":
		return servePrefs(r), nil
	case "GET /export/me", "HEAD /export/me":
		return serveExportMe(r), nil
	case "GET /session", "HEAD /session":
		return serveSession(r), nil
	case "POST /checkout":
		return serveCheckout(r), nil
	case "GET /portal", "HEAD /portal":
		return servePortal(r), nil
	case "POST /hooks/stripe":
		return serveStripeWebhook(r), nil
	case "GET /admin/me":
		return serveAdminMe(r), nil
	case "GET /admin/members":
		return serveAdminMembers(r), nil
	case "POST /admin/members":
		if first(r.Query["view"]) == "podcast" {
			return ownerRoute(r, servePodcastSave), nil
		}
		if first(r.Query["view"]) == "podcast_feed_revoke" {
			return ownerRoute(r, servePodcastFeedRevoke), nil
		}
		if first(r.Query["view"]) == "deliveries" {
			return serveAdminDeliveryAction(r), nil
		}
		if v := first(r.Query["view"]); v == "person_open" || v == "person_answers" {
			return adminRoute(r, servePersonAdminAction), nil
		}
		if directoryActionRequested(r) {
			return serveAdminDirectoryAction(r), nil
		}
		return serveAdminAddMember(r), nil
	case "POST /admin/members/{id}/labels":
		return serveAdminLabels(r), nil
	case "POST /admin/members/{id}/comp":
		return serveAdminComp(r), nil
	case "POST /admin/members/{id}/delete":
		return serveAdminErase(r), nil
	case "GET /admin/members.csv", "HEAD /admin/members.csv":
		return serveMembersCSV(r), nil
	case "GET /admin/tiers":
		return serveAdminTiers(r), nil
	case "POST /admin/tiers":
		return serveAdminSaveTier(r), nil
	case "POST /admin/tiers/{id}/sync":
		return serveAdminTierSync(r), nil
	case "POST /admin/tiers/{id}/archive":
		return serveAdminTierArchive(r), nil
	case "POST /admin/stripe/test":
		return serveAdminStripeTest(r), nil
	}
	if resp, ok := newsletterRoute(r); ok {
		return resp, nil
	}
	if resp, ok := importRoute(r); ok {
		return resp, nil
	}
	if resp, ok := coursesRoute(r); ok {
		return resp, nil
	}
	return plain(http.StatusNotFound, "not found"), nil
}

// signInRoutes answer 404 while sign_in_enabled is off (feed-only mode). The
// public feed, webhooks, unsubscribe and newsletter links, and the admin routes
// stay open.
var signInRoutes = map[string]bool{
	"POST /signup": true, "POST /signin": true,
	"GET /verify": true, "HEAD /verify": true, "POST /verify": true,
	"POST /signout": true, "POST /save": true, "POST /unsave": true, "POST /prefs": true,
	"GET /export/me": true, "HEAD /export/me": true,
	"POST /checkout": true, "GET /portal": true, "HEAD /portal": true,
	"POST /complete": true, "POST /enrol": true, "POST /withdraw": true,
	"GET /session": true, "HEAD /session": true,
	"GET /podcast/{file}": true, "HEAD /podcast/{file}": true,
}

// signInGate answers a gated route with 404 while sign-in is off. It fails
// open: when the settings cannot be read the route goes on as it always did.
// Settings are read only for gated routes.
func signInGate(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	if !signInRoutes[r.Method+" "+r.Pattern] {
		return sdk.HTTPResponse{}, false
	}
	s, err := loadSettings()
	if err != nil {
		return sdk.HTTPResponse{}, false
	}
	if !s.signInEnabled() {
		return plain(http.StatusNotFound, "not found"), true
	}
	return sdk.HTTPResponse{}, false
}

func plain(code int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		Body:    body,
	}
}

func jsonReply(code int, v any) sdk.HTTPResponse {
	b, _ := json.Marshal(v)
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
		Body:    string(b),
	}
}

// failReply is the body of every JSON error.
func failReply(code int, msg string) sdk.HTTPResponse {
	return jsonReply(code, map[string]any{"ok": false, "error": msg})
}

func forbidden() sdk.HTTPResponse   { return failReply(http.StatusForbidden, "not allowed") }
func unavailable() sdk.HTTPResponse { return failReply(http.StatusServiceUnavailable, "unavailable") }

// see answers 303 to a validated same-site path.
func see(to string, cookies ...sdk.SetCookie) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:     http.StatusSeeOther,
		Headers:    map[string]string{"Location": to, "Cache-Control": "no-store"},
		SetCookies: cookies,
	}
}

// clearCookie overwrites a cookie: the host cannot delete one, and rejects a
// negative max_age.
func clearCookie(name string) sdk.SetCookie { return sdk.SetCookie{Name: name, Value: "", MaxAge: 1} }
