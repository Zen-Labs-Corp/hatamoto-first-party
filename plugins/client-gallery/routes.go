package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnHTTP(serve) }

// maxBodyBytes is the largest JSON body an admin route reads.
const maxBodyBytes = 16 << 10

// serve answers the routes. It never returns a Go error and never puts host
// or database error text in a body. The door, find, pick, note and send routes
// are public; any other pattern answers 404 without a host call.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	if res, ok := serveAdmin(r); ok {
		return res, nil
	}
	if res, ok := servePublic(r); ok {
		return res, nil
	}
	return plain(http.StatusNotFound, "not found"), nil
}

// serveAdmin answers the admin routes; each case calls a handler that
// refuses a request without a user before any host call. It returns false for
// any other pattern.
func serveAdmin(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	get := r.Method == http.MethodGet
	switch {
	case get && r.Pattern == "/admin/galleries":
		return serveGalleryList(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}/delete":
		return serveGalleryDelete(r), true
	case get && r.Pattern == "/admin/galleries/{id}/preview":
		return serveGalleryPreview(r), true
	case get && r.Pattern == "/admin/galleries/{id}":
		return serveGalleryRead(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}":
		return serveGalleryUpdate(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries":
		return serveGalleryCreate(r), true
	case get && r.Pattern == "/admin/galleries/{id}/activity":
		return serveActivity(r), true
	case get && r.Pattern == "/admin/galleries/{id}/picks":
		return serveOwnerPicks(r), true
	case get && r.Pattern == "/admin/galleries/{id}/picks.csv":
		return serveOwnerPicksCSV(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}/picks/reopen":
		return serveOwnerReopen(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}/invite":
		return serveInvite(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}/extend":
		return serveExtend(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}/close":
		return serveClose(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}/reopen":
		return serveReopenGallery(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}/visitors/{visitor}/delete":
		return serveDeleteVisitor(r), true
	case r.Method == http.MethodPost && r.Pattern == "/admin/galleries/{id}/data/delete":
		return serveDeleteData(r), true
	case get && r.Pattern == "/admin/folders":
		return serveFolders(r), true
	}
	return sdk.HTTPResponse{}, false
}

// ownerOnly reports whether u is the owner. Routes without a roles key in the
// manifest are owner-only; the handler checks it as well.
func ownerOnly(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// decodeBody reads a JSON body of at most 16 KiB into v and refuses unknown
// keys and trailing data. It returns an error message, empty when the body is fine.
func decodeBody(r sdk.HTTPRequest, v any) string {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return "bad request"
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return "bad request"
	}
	if _, err := dec.Token(); err != io.EOF {
		return "bad request"
	}
	return ""
}

// plain answers a text body.
func plain(code int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		Body:    body,
	}
}

// jsonReply answers a JSON body that browsers must not cache.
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

// forbidden answers 403 for a request without a user or the wrong role.
func forbidden() sdk.HTTPResponse { return failReply(http.StatusForbidden, "not allowed") }

// unavailable answers 503 when the host or database failed.
func unavailable() sdk.HTTPResponse { return failReply(http.StatusServiceUnavailable, "unavailable") }

// badRequest answers 400 with a short message.
func badRequest(msg string) sdk.HTTPResponse { return failReply(http.StatusBadRequest, msg) }

// unprocessable answers 422 with a message the owner can act on.
func unprocessable(msg string) sdk.HTTPResponse {
	return failReply(http.StatusUnprocessableEntity, msg)
}
