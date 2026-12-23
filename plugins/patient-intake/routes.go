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
	if res, ok := serveAdmin(r); ok {
		return res, nil
	}
	post := r.Method == http.MethodPost
	switch {
	case r.Method == http.MethodGet && r.Pattern == routeStart:
		return serveStart(r), nil
	case post && r.Pattern == routeStep:
		return serveStep(r), nil
	case post && r.Pattern == routeSign:
		return serveSign(r), nil
	case post && r.Pattern == routeUnchanged:
		return serveUnchanged(r), nil
	}
	return plain(http.StatusNotFound, "not found"), nil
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
