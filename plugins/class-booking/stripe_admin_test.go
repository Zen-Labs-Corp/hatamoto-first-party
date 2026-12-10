package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func stripeAdminHost(t *testing.T, settings string) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = settings
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case lastWebhookSQL:
			return `"2026-12-10T05:00:00Z"`, nil
		case productsSQL:
			return `[{"id":1,"name":"Sample Pack","kind":"pack","price_cents":10000,"currency":"EUR","applies_to":"all","stripe_price_key":"","active":true},
			 {"id":2,"name":"Old","kind":"pack","price_cents":10000,"currency":"EUR","applies_to":"all","stripe_price_id":"price_1","stripe_price_key":"10000:EUR:once","active":true},
			 {"id":3,"name":"Archived","kind":"pack","price_cents":10000,"currency":"EUR","applies_to":"all","stripe_price_key":"","active":false}]`, nil
		}
		return "null", nil
	}
	return h
}

func TestStripeAdminOwnerOnly(t *testing.T) {
	stripeAdminHost(t, `{}`)
	if code, _ := adminGet(t, "/admin/stripe", nil, asOwner, nil); code != http.StatusOK {
		t.Errorf("owner: %d", code)
	}
	for name, u := range map[string]*sdk.HTTPUser{"editor": asEditor, "viewer": asViewer, "nobody": nil} {
		if code, _ := adminGet(t, "/admin/stripe", nil, u, nil); code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, code)
		}
	}
}

func TestStripeAdminNoSecrets(t *testing.T) {
	stripeAdminHost(t, `{"stripe_secret_key":"`+testStripeKey+`","stripe_webhook_secret":"`+testStripeSecret+`"}`)
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/stripe", Pattern: "/admin/stripe", User: asOwner})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{testStripeKey, testStripeSecret, "fakekey", "fakehook", "sk_", "whsec_"} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("body contains %q: %s", bad, res.Body)
		}
	}
	code, out := adminGet(t, "/admin/stripe", nil, asOwner, nil)
	if code != http.StatusOK || out["secret_key_set"] != true || out["webhook_secret_set"] != true || out["ready"] != true ||
		out["webhook_path"] != "/p/class-booking/stripe/webhook" || out["products_pending"] != float64(1) || out["last_webhook_at"] != "2026-12-10T05:00:00Z" {
		t.Errorf("%d %v", code, out)
	}
	events, _ := out["events"].([]any)
	if len(events) != 9 {
		t.Errorf("events %v", events)
	}
	for _, e := range events {
		if !hookTypes[e.(string)] {
			t.Errorf("event %v", e)
		}
	}
}

func TestStripeAdminMode(t *testing.T) {
	for settings, want := range map[string]string{
		`{"stripe_secret_key":"sk_test_fakekey001","stripe_webhook_secret":"whsec_fakehook01"}`: "test",
		`{"stripe_secret_key":"rk_live_fakekey001","stripe_webhook_secret":"whsec_fakehook01"}`: "live",
		`{}`: "",
	} {
		stripeAdminHost(t, settings)
		_, out := adminGet(t, "/admin/stripe", nil, asOwner, nil)
		if out["mode"] != want {
			t.Errorf("%s: mode %v, want %q", settings, out["mode"], want)
		}
	}
	stripeAdminHost(t, `{"stripe_secret_key":"sk_test_fakekey001"}`)
	if _, out := adminGet(t, "/admin/stripe", nil, asOwner, nil); out["ready"] != false || out["secret_key_set"] != true || out["webhook_secret_set"] != false {
		t.Errorf("half configured: %v", out)
	}
}
