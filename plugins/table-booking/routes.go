package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnHTTP(serve) }

// serve answers the routes. It never returns a Go error and never puts host
// or database error text in a body. Public routes are answered before the
// admin dispatch, which refuses anyone who is not staff.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	if h, ok := publicRoutes[routeMethod(r)+" "+r.Pattern]; ok {
		return h(r), nil
	}
	if !strings.HasPrefix(r.Pattern, "/admin/") {
		return plain(http.StatusNotFound, "not found"), nil // an unserved public pattern
	}
	if res, ok := serveAdmin(r); ok {
		return res, nil
	}
	return plain(http.StatusNotFound, "not found"), nil
}

// publicRoutes maps "METHOD pattern" to the handler of a public route (guests,
// no login). Each route file registers its own from init().
var publicRoutes = map[string]func(sdk.HTTPRequest) sdk.HTTPResponse{}

func publicRoute(key string, h func(sdk.HTTPRequest) sdk.HTTPResponse) { publicRoutes[key] = h }

// routeMethod is the request method, HEAD as GET (core mounts GET routes,
// which also match HEAD).
func routeMethod(r sdk.HTTPRequest) string {
	if r.Method == http.MethodHead {
		return http.MethodGet
	}
	return r.Method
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
func badRequest() sdk.HTTPResponse  { return failReply(http.StatusBadRequest, "bad request") }
