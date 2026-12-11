package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var (
	asOwner  = &sdk.HTTPUser{ID: "u-owner", Role: "owner"}
	asEditor = &sdk.HTTPUser{ID: "u-editor", Role: "editor"}
)

// adminRequest runs one admin request through serve and decodes the JSON body.
func adminRequest(t *testing.T, r sdk.HTTPRequest) (int, map[string]any) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if strings.HasPrefix(res.Headers["Content-Type"], "application/json") {
		if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
			t.Fatalf("%s %s: body %q: %v", r.Method, r.Pattern, res.Body, err)
		}
	}
	return res.Status, body
}

func adminGet(t *testing.T, pattern string, user *sdk.HTTPUser, query map[string][]string) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, User: user, Query: query})
}

func adminPost(t *testing.T, pattern string, pathValues map[string]string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodPost, Path: pattern, Pattern: pattern, PathValues: pathValues, User: user, Body: body})
}

// adminRequestID runs GET /admin/bookings/{id} as "editor", "owner" or nobody.
func adminRequestID(t *testing.T, role, id string) (int, map[string]any) {
	t.Helper()
	var u *sdk.HTTPUser
	switch role {
	case "editor":
		u = asEditor
	case "owner":
		u = asOwner
	}
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/bookings/" + id, Pattern: "/admin/bookings/{id}",
		PathValues: map[string]string{"id": id}, User: u})
}
