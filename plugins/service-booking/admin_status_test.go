package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestStatusRefusesWithoutUser(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := adminGet(t, "/admin/status", nil, nil); code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", code)
	}
	if len(h.calls)+len(h.claimCalls) != 0 {
		t.Error("a refused request reached the database")
	}
}

func TestStatusListsStaffAndServices(t *testing.T) {
	for _, user := range []string{"owner", "editor"} {
		h := newFakeHost(t)
		h.answer = func(c call) (string, error) {
			if strings.HasPrefix(c.sql, "WITH c AS") {
				return "false", nil
			}
			return `{"ok":true,"staff":[{"id":1,"name":"Priya","linked":true,"active":true,"bookable":true}],
"services":[{"service_id":"s1","name":"Cut","duration_minutes":60,"active":true,"bookable_online":true}],
"resources":1,"upcoming_bookings":0,"live_holds":0,"synced_at":null}`, nil
		}
		u := asOwner
		if user == "editor" {
			u = asEditor
		}
		code, body := adminGet(t, "/admin/status", u, nil)
		if code != http.StatusOK || body["ok"] != true {
			t.Fatalf("%s: %d %v", user, code, body)
		}
		if s, _ := body["staff"].([]any); len(s) != 1 {
			t.Errorf("%s: staff = %v", user, body["staff"])
		}
		if s, _ := body["services"].([]any); len(s) != 1 {
			t.Errorf("%s: services = %v", user, body["services"])
		}
		if len(h.claimCalls) != 1 {
			t.Errorf("%s: the status call made %d sync claims, want 1", user, len(h.claimCalls))
		}
		if c := h.dbCalls(); len(c) != 1 {
			t.Errorf("%s: calls = %+v", user, c)
		} else {
			assertGuardWords(t, c[0].sql)
		}
	}
}

func TestStatusSyncsWhenDue(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH c AS") {
			return "true", nil
		}
		return `{"ok":true,"staff":[],"services":[]}`, nil
	}
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"id":"s1","name":"Cut","status":"published"}],"next_cursor":null}`, nil
	}
	if code, _ := adminGet(t, "/admin/status", asOwner, nil); code != http.StatusOK {
		t.Fatal(code)
	}
	if len(h.entityCalls) != 2 {
		t.Errorf("entity calls = %d, want both schemas listed", len(h.entityCalls))
	}
}

func TestStatusUnavailableOnHostError(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("host down") }
	if code, body := adminGet(t, "/admin/status", asOwner, nil); code != http.StatusServiceUnavailable || body["error"] != "unavailable" {
		t.Errorf("%d %v", code, body)
	}
}
