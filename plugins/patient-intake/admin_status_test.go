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

func adminGet(t *testing.T, pattern string, user *sdk.HTTPUser) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, User: user})
}

func TestStatusRefusesWithoutUser(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := adminGet(t, "/admin/status", nil); code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", code)
	}
	if len(h.calls) != 0 {
		t.Error("a refused request reached the database")
	}
}

func TestStatusAnswersStaff(t *testing.T) {
	for name, u := range map[string]*sdk.HTTPUser{"owner": asOwner, "editor": asEditor} {
		h := newFakeHost(t)
		h.settings = `{"notify_email":"desk@example.test","guardian_age":18,"demo_banner":true}`
		h.answer = func(c call) (string, error) {
			return `{"ok":true,"forms":2,"live":1,"starters":6,"consent_texts":4,"person_key":false}`, nil
		}
		code, body := adminGet(t, "/admin/status", u)
		if code != http.StatusOK || body["ok"] != true || body["db"] != true {
			t.Fatalf("%s: %d %v", name, code, body)
		}
		if body["role"] != name || body["starters"] != float64(6) {
			t.Errorf("%s: body %v", name, body)
		}
		set, _ := body["settings"].(map[string]any)
		if set["guardian_age"] != float64(18) || set["demo_banner"] != true ||
			set["notify_email_set"] != true || set["contact_phone_set"] != false {
			t.Errorf("%s: settings %v", name, set)
		}
		if strings.Contains(jsonString(body), "desk@example.test") {
			t.Errorf("%s: the notice address is in the body", name)
		}
		if len(h.calls) != 1 {
			t.Errorf("%s: %d db calls, want 1", name, len(h.calls))
		}
	}
}

func TestStatusDatabaseErrorIsSoft(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrCapabilityDenied, Message: "no db grant: secret detail"}
	}
	code, body := adminGet(t, "/admin/status", asEditor)
	if code != http.StatusOK || body["ok"] != true || body["db"] != false || body["warning"] != "grantDb" {
		t.Fatalf("%d %v", code, body)
	}
	if strings.Contains(jsonString(body), "secret detail") {
		t.Error("host error text in the body")
	}
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestPGStatusCounts(t *testing.T) {
	openPG(t)
	if err := ensureStarters(); err != nil {
		t.Fatal(err)
	}
	if _, err := personKey(); err != nil {
		t.Fatal(err)
	}
	code, body := adminGet(t, "/admin/status", asEditor)
	if code != http.StatusOK || body["db"] != true {
		t.Fatalf("%d %v", code, body)
	}
	if body["starters"] != float64(6) || body["consent_texts"] != float64(4) || body["forms"] != float64(0) ||
		body["live"] != float64(0) || body["person_key"] != true {
		t.Errorf("counts: %v", body)
	}
}
