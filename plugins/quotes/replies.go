package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// maxBodyBytes caps every JSON request body.
const maxBodyBytes = 16 << 10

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

func forbidden() sdk.HTTPResponse { return plain(http.StatusForbidden, "not allowed") }
func notFound() sdk.HTTPResponse  { return plain(http.StatusNotFound, "not found") }
func unavailable() sdk.HTTPResponse {
	return plain(http.StatusServiceUnavailable, "try again in a moment")
}

// ownerOnly reports whether u is the owner. Routes without a roles key in the
// manifest are owner-only; the handler checks it as well.
func ownerOnly(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// decodeBody reads a JSON body of at most 16 KiB into v and refuses unknown
// keys and trailing data. It returns an error message, empty when the body is fine.
func decodeBody(r sdk.HTTPRequest, v any) string { return decodeBodyMax(r, v, maxBodyBytes) }

// decodeBodyMax is decodeBody with its own size cap in bytes.
func decodeBodyMax(r sdk.HTTPRequest, v any, max int) string {
	if r.BodyB64 != "" || len(r.Body) > max {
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

// pathID reads {id}; ok is false for anything that is not a positive number.
func pathID(r sdk.HTTPRequest) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	return id, err == nil && id > 0
}

func queryValue(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}
