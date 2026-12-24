package main

import (
	"slices"
	"strings"
	"testing"
)

const (
	probeSessions = "POST " + stripeAPI + "/v1/checkout/sessions"
	probeRefunds  = "POST " + stripeAPI + "/v1/refunds"
	probeProducts = "GET " + stripeAPI + "/v1/products?limit=1"
)

// scopeRig is the tiers rig with courses switched on and a key that reads.
func scopeRig(t *testing.T, courses bool) (*fakeHost, *stripeFake) {
	t.Helper()
	h, _, st := tiersRig(t, true)
	if courses {
		h.settings = strings.Replace(h.settings, "}", `,"courses_enabled":"on"}`, 1)
	}
	st.answers[probeProducts] = [2]string{"200", `{"data":[]}`}
	return h, st
}

func TestStripeTestNamesMissingScopes(t *testing.T) {
	t.Run("refunds scope missing", func(t *testing.T) {
		h, st := scopeRig(t, true)
		st.answers[probeSessions] = [2]string{"400", `{"error":{"message":"` + testStripeKey + `"}}`}
		st.answers[probeRefunds] = [2]string{"403", `{}`}
		_, body := adminPost(t, "/admin/stripe/test", nil, asOwner, "")
		if body["ok"] != true || body["mode"] != "test" || !slices.Equal(toStrings(body["missing"]), []string{"Refunds (write)"}) {
			t.Fatalf("%v", body)
		}
		for _, c := range st.calls[1:] {
			if _, has := c.headers["Idempotency-Key"]; has || c.form().Get("amount") != "" || c.method != "POST" {
				t.Errorf("probe %s %s %v", c.method, c.url, c.headers)
			}
		}
		if f := st.calls[2].form(); f.Get("payment_intent") != "pi_scope_probe" || len(f) != 1 {
			t.Errorf("refund probe form %v", f)
		}
		if st.calls[1].body != "" {
			t.Errorf("session probe body %q", st.calls[1].body)
		}
		assertNoSecrets(t, h.logs, testStripeKey, testStripeSecret)
	})
	t.Run("both scopes present", func(t *testing.T) {
		_, st := scopeRig(t, true)
		st.answers[probeSessions] = [2]string{"400", `{}`}
		st.answers[probeRefunds] = [2]string{"404", `{}`}
		_, body := adminPost(t, "/admin/stripe/test", nil, asOwner, "")
		if _, has := body["missing"]; has || body["ok"] != true {
			t.Fatalf("%v", body)
		}
	})
	t.Run("both missing", func(t *testing.T) {
		_, st := scopeRig(t, true)
		st.answers[probeSessions] = [2]string{"401", `{}`}
		st.answers[probeRefunds] = [2]string{"401", `{}`}
		_, body := adminPost(t, "/admin/stripe/test", nil, asOwner, "")
		if !slices.Equal(toStrings(body["missing"]), []string{"Checkout Sessions (write)", "Refunds (write)"}) {
			t.Fatalf("%v", body)
		}
	})
	t.Run("courses off makes the old calls only", func(t *testing.T) {
		_, st := scopeRig(t, false)
		_, body := adminPost(t, "/admin/stripe/test", nil, asOwner, "")
		if len(st.calls) != 1 || st.calls[0].method != "GET" || !strings.HasSuffix(st.calls[0].url, "/v1/products?limit=1") || len(body) != 2 || body["ok"] != true || body["mode"] != "test" {
			t.Fatalf("%v calls %d", body, len(st.calls))
		}
	})
	t.Run("an unclear answer is not listed", func(t *testing.T) {
		_, st := scopeRig(t, true)
		st.answers[probeSessions] = [2]string{"503", `{}`}
		st.answers[probeRefunds] = [2]string{"429", `{}`}
		_, body := adminPost(t, "/admin/stripe/test", nil, asOwner, "")
		if _, has := body["missing"]; has || body["ok"] != true {
			t.Fatalf("%v", body)
		}
	})
	t.Run("a failing key check skips the probes", func(t *testing.T) {
		_, st := scopeRig(t, true)
		st.answers[probeProducts] = [2]string{"401", `{}`}
		_, body := adminPost(t, "/admin/stripe/test", nil, asOwner, "")
		if body["ok"] != false || body["reason"] != "refused" || len(st.calls) != 1 {
			t.Fatalf("%v calls %d", body, len(st.calls))
		}
	})
}
