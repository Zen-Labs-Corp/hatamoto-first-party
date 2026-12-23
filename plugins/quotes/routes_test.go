package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func routeRequest(method, pattern string, user *sdk.HTTPUser) sdk.HTTPRequest {
	r := req(user, "7", `{}`)
	r.Method, r.Pattern = method, pattern
	return r
}

func TestEveryRouteRefusesAnonymous(t *testing.T) {
	h := newFakeHost(t)
	for _, rt := range routeRoles {
		resp, err := serve(routeRequest(rt.method, rt.path, nil))
		if err != nil || resp.Status != http.StatusForbidden {
			t.Errorf("%s %s as guest: %d, %v", rt.method, rt.path, resp.Status, err)
		}
	}
	if len(h.dbCalls()) != 0 || len(h.other) != 0 || len(h.logs) != 0 {
		t.Errorf("a guest caused host calls: db %d other %v logs %v", len(h.dbCalls()), h.other, h.logs)
	}
}

func TestEveryManifestRouteIsServed(t *testing.T) {
	m := loadManifest(t)
	for _, rt := range m.Routes {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return "[]", nil }
		resp, err := serve(routeRequest(rt.Method, rt.Path, owner))
		if err != nil {
			t.Errorf("%s %s: Go error %v", rt.Method, rt.Path, err)
		}
		if resp.Body == noSuchRoute {
			t.Errorf("%s %s is in the manifest but not served", rt.Method, rt.Path)
		}
	}
}

func TestEditorCannotExportCSV(t *testing.T) {
	h := newFakeHost(t)
	resp, err := serve(routeRequest("GET", "/admin/exports/customers.csv", editor))
	if err != nil || resp.Status != http.StatusForbidden || len(h.dbCalls()) != 0 {
		t.Fatalf("editor csv: %d %v, db calls %d", resp.Status, err, len(h.dbCalls()))
	}
}

func TestUnknownPattern(t *testing.T) {
	newFakeHost(t)
	for _, c := range [][2]string{{"GET", "/admin/nothing"}, {"DELETE", "/admin/inbox"}, {"GET", "/admin/requests/{id}/status"}} {
		resp, err := serve(routeRequest(c[0], c[1], owner))
		if err != nil || resp.Status != http.StatusNotFound || !strings.Contains(resp.Body, noSuchRoute) {
			t.Errorf("%s %s: %d %q %v", c[0], c[1], resp.Status, resp.Body, err)
		}
	}
}
