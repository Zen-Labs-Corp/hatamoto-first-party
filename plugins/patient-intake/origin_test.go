package main

import (
	"testing"

	"hatamoto.dev/sdk"
)

// TestOriginOf: only an absolute http(s) URL gives an origin.
func TestOriginOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://site.example/intake?x=1": "https://site.example",
		"http://site.example:8080/a/b":    "http://site.example:8080",
		"ftp://site.example/intake":       "",
		"":                                "",
		"//site.example/intake":           "",
		"/intake":                         "",
		"https://":                        "",
	} {
		if got := originOf(in); got != want {
			t.Errorf("originOf(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSiteOrigin: the origin comes from entities.get for the /intake path.
func TestSiteOrigin(t *testing.T) {
	h := newFakeHost(t)
	var gotPath any
	reply, fail := `{"url":"https://site.example/intake"}`, false
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesGet {
			return inner(fn, args, out)
		}
		gotPath = args.(map[string]any)["path"]
		if fail {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "x"}
		}
		return jsonInto(reply, out)
	}
	_ = h
	if got := siteOrigin(); got != "https://site.example" || gotPath != "/intake" {
		t.Errorf("siteOrigin = %q for path %v", got, gotPath)
	}
	reply = `{"url":""}`
	if got := siteOrigin(); got != "" {
		t.Errorf("siteOrigin without url = %q", got)
	}
	fail = true
	if got := siteOrigin(); got != "" {
		t.Errorf("siteOrigin on host error = %q", got)
	}
}
