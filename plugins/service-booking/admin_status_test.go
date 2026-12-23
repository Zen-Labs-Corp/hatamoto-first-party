package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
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
	h.entities = func(fn string, _ map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"https://salon.test/appointments"}`, nil
		}
		return `{"items":[{"id":"s1","name":"Cut","status":"published"}],"next_cursor":null}`, nil
	}
	if code, _ := adminGet(t, "/admin/status", asOwner, nil); code != http.StatusOK {
		t.Fatal(code)
	}
	if len(h.entityCalls) != 3 { // both schemas listed, plus the site address lookup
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

func TestStatusWarnsWithoutStripeKeys(t *testing.T) {
	const doc = `{"ok":true,"staff":[],"services":[],"services_need_payment":2}`
	run := func(settings string) map[string]any {
		h := newFakeHost(t)
		h.settings = settings
		h.entities = func(string, map[string]any) (string, error) {
			return `{"url":"https://salon.test/appointments"}`, nil
		}
		h.answer = func(c call) (string, error) {
			if strings.HasPrefix(c.sql, "WITH c AS") {
				return "false", nil
			}
			return doc, nil
		}
		code, body := adminGet(t, "/admin/status", asOwner, nil)
		if code != http.StatusOK {
			t.Fatalf("%d %v", code, body)
		}
		return body
	}
	body := run(`{}`)
	warn, _ := body["warnings"].([]any)
	if len(warn) != 1 || warn[0] != "Online payment is not set up: 2 services that take a deposit or a card show Call to book. Add the Stripe keys in Settings." {
		t.Errorf("warnings = %v", body["warnings"])
	}
	pay, _ := body["payments"].(map[string]any)
	if pay["stripe_ready"] != false || pay["services_need_payment"] != float64(2) {
		t.Errorf("payments = %v", pay)
	}
	if _, leaked := body["services_need_payment"]; leaked {
		t.Error("the raw count is also at the top level")
	}

	keyed := run(`{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`)
	if warn, _ := keyed["warnings"].([]any); len(warn) != 0 {
		t.Errorf("warnings with keys = %v", keyed["warnings"])
	}
	pay, _ = keyed["payments"].(map[string]any)
	if pay["stripe_ready"] != true || pay["test_mode"] != true {
		t.Errorf("payments with keys = %v", pay)
	}
	raw, _ := json.Marshal(keyed)
	if strings.Contains(string(raw), "sk_test_") || strings.Contains(string(raw), "whsec_") {
		t.Errorf("the answer carries key text: %s", raw)
	}
}

func TestStatusWarnsWithoutSiteAddress(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH c AS") {
			return "false", nil
		}
		return `{"ok":true,"staff":[],"services":[],"services_need_payment":0}`, nil
	}
	h.entities = func(string, map[string]any) (string, error) { return `{"url":""}`, nil }
	code, body := adminGet(t, "/admin/status", asOwner, nil)
	warn, _ := body["warnings"].([]any)
	if code != http.StatusOK || len(warn) != 1 || warn[0] != siteAddressWarning {
		t.Errorf("%d warnings = %v", code, body["warnings"])
	}
}

func TestStatusWarnsWithoutAreas(t *testing.T) {
	run := func(visits int, areasDoc string) map[string]any {
		invalidateAreas()
		t.Cleanup(invalidateAreas)
		h := newFakeHost(t)
		h.answer = func(c call) (string, error) {
			if strings.HasPrefix(c.sql, "WITH c AS") {
				return "false", nil
			}
			return `{"ok":true,"staff":[],"services":[],"services_need_payment":0,"visit_services":` + strconv.Itoa(visits) + `}`, nil
		}
		h.entities = func(fn string, _ map[string]any) (string, error) {
			if fn == sdk.FnEntitiesGet {
				return `{"url":"https://salon.test/appointments"}`, nil
			}
			return areasDoc, nil
		}
		code, body := adminGet(t, "/admin/status", asOwner, nil)
		if code != http.StatusOK {
			t.Fatalf("%d %v", code, body)
		}
		if _, leaked := body["visit_services"]; leaked {
			t.Error("the raw count is at the top level")
		}
		a, _ := body["areas"].(map[string]any)
		return a
	}
	if a := run(1, `{"items":[],"next_cursor":null}`); a["warning"] != noAreasWarning || a["type"] != "service-area" || a["count"] != 0.0 {
		t.Errorf("no areas: %v", a)
	}
	if a := run(0, `{"items":[],"next_cursor":null}`); a["warning"] != "" {
		t.Errorf("no at-customer service must not warn: %v", a)
	}
	if a := run(2, twoAreas); a["warning"] != "" || a["count"] != 2.0 {
		t.Errorf("with areas: %v", a)
	}
}
