package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func adminReq(method, pattern, body string, values map[string]string) sdk.HTTPRequest {
	r := req(owner, "", body)
	r.Method, r.Pattern, r.PathValues = method, pattern, values
	return r
}

func TestDatesRoutesAreOffWithoutResourceType(t *testing.T) {
	routes := []struct{ method, pattern, body string }{
		{"GET", "/admin/calendar", ""},
		{"POST", "/admin/dates/hold", `{"resource":"hall","date":"2030-03-20","request_id":1}`},
		{"POST", "/admin/dates/close", `{"resource":"","date":"2030-03-20"}`},
		{"POST", "/admin/dates/{id}/extend", ""},
		{"POST", "/admin/dates/{id}/release", ""},
		{"POST", "/admin/dates/{id}/reopen", ""},
		{"POST", "/admin/queue", `{"resource":"hall","date":"2030-03-20","request_id":1}`},
		{"POST", "/admin/queue/{id}/remove", ""},
	}
	for _, c := range routes {
		h := newFakeHost(t)
		resp, err := serve(adminReq(c.method, c.pattern, c.body, map[string]string{"id": "5"}))
		if err != nil || resp.Status != http.StatusNotFound {
			t.Errorf("%s %s = %d, %v", c.method, c.pattern, resp.Status, err)
		}
		if len(h.calls) != 0 {
			t.Errorf("%s %s made %d database calls", c.method, c.pattern, len(h.calls))
		}
	}
}

func TestDatesRoutesRefuseBadBodies(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"resource_type":"room"}`
	for name, c := range map[string]struct{ pattern, body string }{
		"hold unknown field": {"/admin/dates/hold", `{"nope":1}`},
		"close long label":   {"/admin/dates/close", `{"date":"2030-03-20","label":"` + strings.Repeat("y", 81) + `"}`},
		"extend too long":    {"/admin/dates/{id}/extend", `{"days":91}`},
		"queue bad body":     {"/admin/queue", `[]`},
	} {
		resp, err := serve(adminReq("POST", c.pattern, c.body, map[string]string{"id": "5"}))
		if err != nil || resp.Status != http.StatusBadRequest {
			t.Errorf("%s = %d %s, %v", name, resp.Status, resp.Body, err)
		}
	}
}

func TestHoldExpiresAtIsEndOfDay(t *testing.T) {
	s := settings{Dates: cleanDates(rawDates{ResourceType: "room"})}
	at := time.Date(2030, 3, 1, 22, 30, 0, 0, time.UTC) // already 2 March in Sydney (UTC+11)
	got := holdExpiresAt(s, at, "Australia/Sydney")
	if want := time.Date(2030, 3, 10, 0, 0, 0, 0, got.Location()); !got.Equal(want) {
		t.Errorf("expires = %v, want %v", got, want)
	}
	if got := holdExpiresAt(s, at, "UTC"); !got.Equal(time.Date(2030, 3, 9, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("utc expires = %v", got)
	}
}
