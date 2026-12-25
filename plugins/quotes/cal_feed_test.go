package main

import (
	"net/http"
	"testing"

	"hatamoto.dev/sdk"
)

func feedReq(file string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: "/cal/{file}", PathValues: map[string]string{"file": file}}
}

func TestCalFeedRefusesBeforeTheDatabase(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"resource_type":"room"}`
	for _, file := range []string{"", "x.ics", newToken(), newToken() + ".txt", newToken()[:40] + ".ics", newToken() + "!.ics"} {
		resp, err := serve(feedReq(file))
		if err != nil || resp.Status != http.StatusNotFound {
			t.Errorf("%q = %d, %v", file, resp.Status, err)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a bad shape made %d database calls", len(h.calls))
	}
}

func TestCalFeedIsOffWithoutResourceType(t *testing.T) {
	h := newFakeHost(t)
	resp, err := serve(feedReq(newToken() + ".ics"))
	if err != nil || resp.Status != http.StatusNotFound || len(h.calls) != 0 {
		t.Errorf("dates off = %d, %v, %d db calls", resp.Status, err, len(h.calls))
	}
	r := adminReq("POST", "/admin/cal/rotate", `{"resource":""}`, nil)
	if resp, _ := serve(r); resp.Status != http.StatusNotFound || len(h.calls) != 0 {
		t.Errorf("rotate with dates off = %d, %d db calls", resp.Status, len(h.calls))
	}
}

func TestCalRotateIsOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"resource_type":"room"}`
	r := adminReq("POST", "/admin/cal/rotate", `{"resource":""}`, nil)
	r.User = &sdk.HTTPUser{Role: "editor"}
	if resp, _ := serve(r); resp.Status != http.StatusForbidden || len(h.calls) != 0 {
		t.Errorf("editor = %d, %d db calls", resp.Status, len(h.calls))
	}
}

func TestCalFeedSQLIsGuarded(t *testing.T) {
	for _, q := range []string{feedTokenSQL, feedEventsSQL, feedRotateSQL} {
		assertGuardWords(t, q)
	}
}
