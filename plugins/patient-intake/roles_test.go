package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// routeRequest is a request for a row of routeRoles.
func routeRequest(method, pattern string, u *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: method, Path: pattern, Pattern: pattern,
		PathValues: map[string]string{"id": "1"}, User: u, Body: "{}"}
}

// TestEditorRoutesLeakNothing calls every owner+editor route as an editor
// against a host whose settings hold private values, and fails when one of
// them reaches a body.
func TestEditorRoutesLeakNothing(t *testing.T) {
	secrets := []string{"desk-secret@example.test", "+0 000 SECRETSECRET"}
	h := newFakeHost(t)
	h.settings = `{"notify_email":"desk-secret@example.test","contact_phone":"+0 000 SECRETSECRET"}`
	h.answer = func(c call) (string, error) {
		return `{"ok":true,"forms":[],"starters":[]}`, nil
	}
	for _, row := range routeRoles {
		if row.access != "owner,editor" {
			continue
		}
		res, err := serve(routeRequest(row.method, row.path, asEditor))
		if err != nil {
			t.Fatal(err)
		}
		if res.Status == http.StatusNotFound && res.Headers["Content-Type"] != "application/json; charset=utf-8" {
			t.Errorf("%s %s is not routed", row.method, row.path)
		}
		for _, s := range secrets {
			if strings.Contains(res.Body, s) {
				t.Errorf("%s %s leaks %q to an editor", row.method, row.path, s)
			}
		}
	}
	for _, l := range h.logs {
		for _, s := range secrets {
			if strings.Contains(l, s) {
				t.Errorf("log line leaks %q", s)
			}
		}
	}
}

// TestOwnerOnlyHandlersRefuseEditor: every owner-only route answers an editor 403.
func TestOwnerOnlyHandlersRefuseEditor(t *testing.T) {
	h := newFakeHost(t)
	for _, row := range routeRoles {
		if row.access != "owner" {
			continue
		}
		res, err := serve(routeRequest(row.method, row.path, asEditor))
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != http.StatusForbidden {
			t.Errorf("%s %s as editor = %d, want 403", row.method, row.path, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused editor request reached the database")
	}
}

// TestEveryAdminRouteRefusesNoUser: a request without a user is refused 403
// before the database is touched.
func TestEveryAdminRouteRefusesNoUser(t *testing.T) {
	h := newFakeHost(t)
	for _, row := range routeRoles {
		res, err := serve(routeRequest(row.method, row.path, nil))
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != http.StatusForbidden {
			t.Errorf("%s %s without a user = %d, want 403", row.method, row.path, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a request without a user reached the database")
	}
}
