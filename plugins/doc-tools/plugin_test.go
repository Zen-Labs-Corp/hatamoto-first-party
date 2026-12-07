package main

import (
	"testing"

	"hatamoto.dev/sdk"
)

func TestStubs(t *testing.T) {
	tests := []struct {
		name, method, pattern string
		status                int
		body, location        string
		json                  bool
	}{
		{"search", "GET", "/search", 200, `{"results":[],"all_url":""}`, "", true},
		{"md", "GET", "/md", 404, "not found", "", false},
		{"feedback", "POST", "/feedback", 303, "", "/?fb=error", false},
		{"ping", "GET", "/ping", 200, `{"feedback":{"retention_days":180,"comment":true}}`, "", true},
		{"admin feedback", "GET", "/admin/feedback", 200, `{"pages":[]}`, "", true},
		{"post search", "POST", "/search", 404, "not found", "", false},
		{"unknown", "GET", "/nope", 404, "not found", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := serve(sdk.HTTPRequest{Method: tc.method, Pattern: tc.pattern})
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != tc.status || res.Body != tc.body {
				t.Fatalf("got %d %q, want %d %q", res.Status, res.Body, tc.status, tc.body)
			}
			if got := res.Headers["Location"]; got != tc.location {
				t.Fatalf("Location %q, want %q", got, tc.location)
			}
			if tc.name == "ping" && res.Headers["Cache-Control"] != "public, max-age=300" {
				t.Fatalf("Cache-Control %q", res.Headers["Cache-Control"])
			}
			if tc.json && res.Headers["Content-Type"] != "application/json; charset=utf-8" {
				t.Fatalf("Content-Type %q", res.Headers["Content-Type"])
			}
		})
	}
}
