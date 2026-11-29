package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func statusRequest(user *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/status", Pattern: "/admin/status", User: user}
}

func TestStatusRefusesNoUser(t *testing.T) {
	h := newFakeHost(t)
	res, err := serve(statusRequest(nil))
	if err != nil || res.Status != http.StatusForbidden || len(h.dbCalls()) != 0 {
		t.Errorf("%d %v, %d db calls", res.Status, err, len(h.dbCalls()))
	}
}

func TestStatusCounts(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"room_types":2,"units":5,"live_holds":1}`, nil }
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		r := statusRequest(&sdk.HTTPUser{Role: "owner"})
		r.Method = method
		res, err := serve(r)
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("%s: %d %v", method, res.Status, err)
		}
		var got map[string]int
		if err := json.Unmarshal([]byte(res.Body), &got); err != nil || got["room_types"] != 2 || got["units"] != 5 || got["live_holds"] != 1 {
			t.Errorf("%s: body %q, %v", method, res.Body, err)
		}
	}
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
	}
}

func TestStatusDBErrorHidesDetail(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("database: relation is missing") }
	res, _ := serve(statusRequest(&sdk.HTTPUser{Role: "editor"}))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(strings.ToLower(res.Body), "database") {
		t.Errorf("%d %q", res.Status, res.Body)
	}
}

func TestUnknownRouteIs404(t *testing.T) {
	newFakeHost(t)
	r := statusRequest(&sdk.HTTPUser{Role: "owner"})
	r.Pattern = "/admin/other"
	if res, _ := serve(r); res.Status != http.StatusNotFound {
		t.Errorf("status %d", res.Status)
	}
	r = statusRequest(&sdk.HTTPUser{Role: "owner"})
	r.Method = http.MethodPost
	if res, _ := serve(r); res.Status != http.StatusNotFound {
		t.Errorf("POST status %d", res.Status)
	}
}
