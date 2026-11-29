package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnHTTP(serve) }

// serve answers the routes. It never returns a Go error and never puts host
// or database error text in a body.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	if res, ok := servePublic(r); ok {
		return res, nil
	}
	if res, ok := serveAdmin(r); ok {
		return res, nil
	}
	// Core mounts GET routes, which also match HEAD; it drops the body of a
	// HEAD answer itself.
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.Pattern == "/admin/status" {
		return serveStatus(r.User), nil
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		switch r.Pattern {
		case routeAdminCheckinList:
			return serveCheckinList(r), nil
		case routeAdminCheckinCard:
			return serveCheckinCard(r), nil
		case routeAdminCheckinCSV:
			return serveCheckinCSV(r), nil
		}
	}
	if r.Method == http.MethodPost && r.Pattern == routeAdminCheckinReveal {
		return serveCheckinReveal(r), nil
	}
	return plain(http.StatusNotFound, "not found"), nil
}

// serveStatus counts what the plugin holds. The manifest limits the route to
// owner and editor; a request without a user is refused here as well.
func serveStatus(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	var out json.RawMessage
	err := dbJSON(`SELECT jsonb_build_object(
 'room_types', (SELECT count(*) FROM stay_room_types WHERE active),
 'units', (SELECT count(*) FROM stay_units WHERE active),
 'live_holds', (SELECT count(*) FROM stay_holds WHERE expires_at > now()))`, &out)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, out)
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
