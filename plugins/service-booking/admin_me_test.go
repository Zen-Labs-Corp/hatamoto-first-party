package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminMe(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome","currency":"GBP"}`
	h.answer = func(call) (string, error) {
		return `{"staff":[{"id":1,"name":"Priya"}],"resources":null,"services":[{"service_id":"cut","name":"Cut","duration_minutes":60,"buffer_after_minutes":0,"staff_ids":null,"resource_ids":[2]}]}`, nil
	}
	if code, _ := adminGet(t, "/admin/me", nil, nil); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	for _, u := range []string{"owner", "editor"} {
		user := asOwner
		if u == "editor" {
			user = asEditor
		}
		code, body := adminGet(t, "/admin/me", user, nil)
		if code != http.StatusOK || body["role"] != u || body["currency"] != "GBP" || body["timezone"] != "Europe/Rome" || body["today"] != "2027-01-01" {
			t.Errorf("%s: %d %v", u, code, body)
		}
		if r, _ := body["resources"].([]any); r == nil || len(r) != 0 {
			t.Errorf("resources = %v, want []", body["resources"])
		}
		svc := body["services"].([]any)[0].(map[string]any)
		if ids, _ := svc["staff_ids"].([]any); ids == nil || len(ids) != 0 {
			t.Errorf("staff_ids = %v, want []", svc["staff_ids"])
		}
	}
	for _, key := range []string{"payment_mode", "price_cents", "price_from_cents", "deposit"} {
		for _, c := range h.dbCalls() {
			if strings.Contains(c.sql, key) {
				t.Errorf("the catalogue statement selects %q", key)
			}
		}
	}
}
