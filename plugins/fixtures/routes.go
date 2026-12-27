package main

import (
	"encoding/json"
	"net/http"
	"slices"

	"hatamoto.dev/sdk"
)

// route is one admin route. owner routes carry no roles in plugin.json (the
// host default is the owner); serve re-checks the role either way.
type route struct {
	owner bool
	h     func(sdk.HTTPRequest) sdk.HTTPResponse
}

// routeTable is keyed "METHOD /pattern", as in plugin.json. Each admin_*.go
// fills it from its init.
var routeTable = map[string]route{}

// publicTable holds the routes served without a user (the calendar feed, the
// result link), keyed like routeTable.
var publicTable = map[string]func(sdk.HTTPRequest) sdk.HTTPResponse{}

func handle(key string, owner bool, h func(sdk.HTTPRequest) sdk.HTTPResponse) {
	routeTable[key] = route{owner, h}
}

var editorRoles = []string{"owner", "editor"}

func handlePublic(key string, h func(sdk.HTTPRequest) sdk.HTTPResponse) { publicTable[key] = h }

// serve answers every route: a public one first, without a user; else unknown
// pattern 404, no user or a role outside the route's roles 403. HEAD is served as GET.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	if h, ok := publicTable[method+" "+r.Pattern]; ok {
		return h(r), nil
	}
	rt, ok := routeTable[method+" "+r.Pattern]
	if !ok {
		return notFound(), nil
	}
	if r.User == nil || !slices.Contains(editorRoles, r.User.Role) || (rt.owner && r.User.Role != "owner") {
		return forbidden(), nil
	}
	resp := rt.h(r)
	if method != http.MethodGet && resp.Status < 400 {
		standingsChanged()
	}
	return resp, nil
}

func jsonReply(code int, v any) sdk.HTTPResponse {
	b, _ := json.Marshal(v)
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
		Body:    string(b),
	}
}

// failReply is the body of every JSON error. It never carries a database or
// host message.
func failReply(code int, msg string) sdk.HTTPResponse {
	return jsonReply(code, map[string]any{"error": msg})
}

func forbidden() sdk.HTTPResponse { return failReply(http.StatusForbidden, "Not allowed.") }
func notFound() sdk.HTTPResponse  { return failReply(http.StatusNotFound, "Not found.") }
func badRequest(msg string) sdk.HTTPResponse {
	return failReply(http.StatusBadRequest, msg)
}
func unavailable() sdk.HTTPResponse {
	return failReply(http.StatusServiceUnavailable, "Fixtures are unavailable right now.")
}
