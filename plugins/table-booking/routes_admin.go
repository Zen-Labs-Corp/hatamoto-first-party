package main

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// maxBodyBytes is the largest JSON body an admin route reads.
const maxBodyBytes = 16 << 10

// adminHandler answers one admin route for a request of an owner or editor.
type adminHandler func(r sdk.HTTPRequest) sdk.HTTPResponse

// adminRoutes maps "METHOD pattern" (the manifest path) to its handler. Each
// route file registers its own from init().
var adminRoutes = map[string]adminHandler{}

func adminRoute(key string, h adminHandler) { adminRoutes[key] = h }

// serveAdmin answers an admin route. The manifest limits each route to owner
// and editor; it is checked again here. It returns false for an unknown route.
func serveAdmin(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	if !staff(r.User) {
		return forbidden(), true
	}
	h, ok := adminRoutes[routeMethod(r)+" "+r.Pattern]
	if !ok {
		return sdk.HTTPResponse{}, false
	}
	return h(r), true
}

// staff reports an owner or an editor.
func staff(u *sdk.HTTPUser) bool { return u != nil && (u.Role == "owner" || u.Role == "editor") }

// isOwner reports the owner, for the routes an editor may not use.
func isOwner(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// maxID keeps ids inside what a JSON number holds exactly.
const maxID = 1 << 53

// pathID is the {id} segment of the route, 1..2^53.
func pathID(r sdk.HTTPRequest) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	return id, err == nil && id >= 1 && id <= maxID
}

// decodeBody reads a JSON body of at most 16 KiB into v and refuses unknown
// keys and trailing data. It reports whether the body is fine.
func decodeBody(r sdk.HTTPRequest, v any) bool {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}
