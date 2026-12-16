package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var adminPatterns = []string{"/admin/status", "/admin/inventory", "/admin/inventory.csv", "/admin/enquiries", "/admin/enquiries.csv", "/admin/geocode"}

func adminRequest(pattern string, user *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, User: user}
}

func TestRoutesRefuseNoUser(t *testing.T) {
	h := newFakeHost(t)
	for _, p := range adminPatterns {
		res, err := serve(adminRequest(p, nil))
		if err != nil || res.Status != http.StatusForbidden {
			t.Errorf("%s: %d %v", p, res.Status, err)
		}
	}
	if len(h.dbCalls()) != 0 || len(h.kvCalls) != 0 {
		t.Errorf("work done for a request without a user: db %d kv %d", len(h.dbCalls()), len(h.kvCalls))
	}
}

func TestRoutesUnknownPathIs404(t *testing.T) {
	newFakeHost(t)
	for _, r := range []sdk.HTTPRequest{
		adminRequest("/admin/other", &sdk.HTTPUser{Role: "owner"}),
		adminRequest("/admin/other", nil),
		{Method: http.MethodPost, Pattern: "/admin/status", User: &sdk.HTTPUser{Role: "owner"}},
	} {
		if res, err := serve(r); err != nil || res.Status != http.StatusNotFound {
			t.Errorf("%s %s: %d %v", r.Method, r.Pattern, res.Status, err)
		}
	}
}

func TestStatusShape(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"n":7}`, nil }
	h.settings = `{"schema_slugs":"listing,offer","currency":"EUR"}`
	h.kv[keyCursor] = json.RawMessage(`{"active":true,"last_complete_at":"2027-01-01T10:00:00Z"}`)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		r := adminRequest("/admin/status", &sdk.HTTPUser{Role: "editor"})
		r.Method = method
		res, err := serve(r)
		if err != nil || res.Status != http.StatusOK || res.Headers["Cache-Control"] != "no-store" {
			t.Fatalf("%s: %d %v %v", method, res.Status, err, res.Headers)
		}
		var got struct {
			Indexed        int64    `json:"indexed"`
			LastReconciled *string  `json:"last_reconciled"`
			PassRunning    *bool    `json:"pass_running"`
			SchemaSlugs    []string `json:"schema_slugs"`
			Currency       string   `json:"currency"`
		}
		if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
			t.Fatal(err)
		}
		if got.Indexed != 7 || got.LastReconciled == nil || *got.LastReconciled != "2027-01-01T10:00:00Z" ||
			got.PassRunning == nil || !*got.PassRunning || len(got.SchemaSlugs) != 2 || got.Currency != "EUR" {
			t.Errorf("%s: body %s", method, res.Body)
		}
	}
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
	}
}

func TestStatusWithoutKVState(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"n":0}`, nil }
	res, _ := serve(adminRequest("/admin/status", &sdk.HTTPUser{Role: "owner"}))
	var got map[string]any
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil || res.Status != http.StatusOK {
		t.Fatalf("%d %s %v", res.Status, res.Body, err)
	}
	if got["last_reconciled"] != nil || got["pass_running"] != false || got["indexed"] != float64(0) {
		t.Errorf("body = %s", res.Body)
	}
}

func TestStatusKVFailureLeavesFieldsNull(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"n":3}`, nil }
	h.kv[keyCursor] = json.RawMessage(`"not an object"`)
	res, _ := serve(adminRequest("/admin/status", &sdk.HTTPUser{Role: "owner"}))
	var got map[string]any
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil || res.Status != http.StatusOK {
		t.Fatalf("%d %s %v", res.Status, res.Body, err)
	}
	if got["last_reconciled"] != nil || got["pass_running"] != nil || got["indexed"] != float64(3) {
		t.Errorf("body = %s", res.Body)
	}
}

func TestRoutesDBErrorHidesDetail(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("database: relation lst_entries is missing") }
	for _, p := range adminPatterns {
		res, _ := serve(adminRequest(p, &sdk.HTTPUser{Role: "owner"}))
		low := strings.ToLower(res.Body)
		if res.Status != http.StatusServiceUnavailable || strings.Contains(low, "database") || strings.Contains(low, "lst_entries") {
			t.Errorf("%s: %d %q", p, res.Status, res.Body)
		}
	}
}

func TestRoutesEnquiryPostRoutes(t *testing.T) {
	h := newFakeHost(t)
	post := sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/enquiries/{id}/status", PathValues: map[string]string{"id": "1"}}
	if res, err := serve(post); err != nil || res.Status != http.StatusForbidden {
		t.Errorf("POST without a user: %d %v", res.Status, err)
	}
	get := adminRequest("/admin/enquiries/{id}/status", &sdk.HTTPUser{Role: "owner"})
	if res, err := serve(get); err != nil || res.Status != http.StatusNotFound {
		t.Errorf("GET status route: %d %v", res.Status, err)
	}
	if len(h.dbCalls()) != 0 || len(h.kvCalls) != 0 {
		t.Errorf("work done: db %d kv %d", len(h.dbCalls()), len(h.kvCalls))
	}
}

func TestRoutesICSIsPublic(t *testing.T) {
	h := newFakeHost(t)
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Pattern: routeICS, PathValues: map[string]string{"token": "bad"}})
	if err != nil || res.Status != http.StatusNotFound {
		t.Errorf("GET without a user: %d %v", res.Status, err)
	}
	res, _ = serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: routeICS, PathValues: map[string]string{"token": "bad"}, User: &sdk.HTTPUser{Role: "owner"}})
	if res.Status != http.StatusNotFound {
		t.Errorf("POST: %d", res.Status)
	}
	if res, _ = serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/enquiries/{id}/confirm", PathValues: map[string]string{"id": "1"}}); res.Status != http.StatusForbidden {
		t.Errorf("POST confirm without a user: %d", res.Status)
	}
	if len(h.kvCalls) != 0 || len(h.dbCalls()) != 0 {
		t.Errorf("work done: kv %d db %d", len(h.kvCalls), len(h.dbCalls()))
	}
}
