package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const refundsURL = "POST https://api.stripe.com/v1/refunds"

func actionReq(id, action string, user *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Pattern: "/admin/placements/{id}/{action}", PathValues: map[string]string{"id": id, "action": action}, User: user}
}

func compReq(body string, user *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Pattern: "/admin/placements", Body: body, User: user}
}

// actionHost answers placement 41 as the given JSON of placementActionSQL.
func actionHost(t *testing.T, row string) (*fakeHost, *stripeFake) {
	h, f := stripeHost(t)
	h.settings = stripeSettings
	h.answer = func(c call) (string, error) {
		if c.sql == placementActionSQL {
			return row, nil
		}
		return "null", nil
	}
	return h, f
}

const paidRow = `{"status":"active","comp":false,"payment_intent":"pi_test_abc123","refund_id":"","amount_minor":2900,"session_id":"cs_test_abc123","kind":"category"}`

func TestPlacementAdminRoutesAreOwnerOnly(t *testing.T) {
	h, f := actionHost(t, paidRow)
	for name, r := range map[string]sdk.HTTPRequest{
		"list":   {Method: "GET", Pattern: "/admin/placements"},
		"csv":    {Method: "GET", Pattern: "/admin/placements.csv"},
		"comp":   compReq(`{"plan_id":3,"scope_id":"site","entity_id":"p1"}`, nil),
		"refund": actionReq("41", "refund", nil),
	} {
		for _, user := range []*sdk.HTTPUser{nil, editor} {
			r.User = user
			if res, _ := serve(r); res.Status != http.StatusForbidden {
				t.Errorf("%s as %v = %d, want 403", name, user, res.Status)
			}
		}
	}
	if len(h.dbCalls()) != 0 || len(f.calls) != 0 {
		t.Error("a refused request reached the database or Stripe")
	}
}

func TestPlacementRefundPostsTheRowsPayment(t *testing.T) {
	h, f := actionHost(t, paidRow)
	f.answers[refundsURL] = [2]string{"200", `{"id":"re_test_abc123"}`}
	res, _ := serve(actionReq("41", "refund", owner))
	if res.Status != 200 {
		t.Fatalf("status %d %s", res.Status, res.Body)
	}
	if len(f.calls) != 1 {
		t.Fatalf("stripe calls = %d", len(f.calls))
	}
	form := f.calls[0].form()
	if form.Get("payment_intent") != "pi_test_abc123" || form.Get("amount") != "2900" || f.calls[0].headers["Idempotency-Key"] != "lst-refund-41" {
		t.Errorf("refund call = %v %v", form, f.calls[0].headers)
	}
	done := planSQLCalls(h, "SET status = 'refunded'")
	if len(done) != 1 || done[0].args[1] != "re_test_abc123" {
		t.Errorf("row update = %+v", done)
	}
	assertGuardWords(t, placementRefundedSQL)
}

func TestPlacementRefundRefusals(t *testing.T) {
	for name, row := range map[string]string{
		"comp":     `{"status":"active","comp":true,"payment_intent":"","refund_id":"","amount_minor":0,"session_id":"","kind":"category"}`,
		"held":     `{"status":"held","comp":false,"payment_intent":"","refund_id":"","amount_minor":2900,"session_id":"cs_test_abc123","kind":"category"}`,
		"already":  `{"status":"refunded","comp":false,"payment_intent":"pi_test_abc123","refund_id":"re_test_abc123","amount_minor":2900,"session_id":"x","kind":"category"}`,
		"no money": `{"status":"active","comp":false,"payment_intent":"","refund_id":"","amount_minor":2900,"session_id":"x","kind":"category"}`,
	} {
		h, f := actionHost(t, row)
		if res, _ := serve(actionReq("41", "refund", owner)); res.Status != http.StatusConflict || len(f.calls) != 0 {
			t.Errorf("%s: %d, stripe calls %d", name, res.Status, len(f.calls))
		}
		if len(writes(h)) != 0 {
			t.Errorf("%s: wrote rows", name)
		}
	}
}

func TestPlacementRefundStripeDownLeavesTheRow(t *testing.T) {
	h, f := actionHost(t, paidRow)
	f.answers[refundsURL] = [2]string{"500", `{"error":"` + testStripeKey + `"}`}
	res, _ := serve(actionReq("41", "refund", owner))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, testStripeKey) {
		t.Errorf("%d %q", res.Status, res.Body)
	}
	if len(writes(h)) != 0 {
		t.Error("the row changed although the refund failed")
	}
	f.answers[refundsURL] = [2]string{"400", `{}`}
	if res, _ := serve(actionReq("41", "refund", owner)); res.Status != http.StatusBadGateway {
		t.Errorf("refused refund = %d, want 502", res.Status)
	}
}

func TestPlacementCancel(t *testing.T) {
	h, f := actionHost(t, `{"status":"held","comp":false,"payment_intent":"","refund_id":"","amount_minor":2900,"session_id":"cs_test_abc123","kind":"site"}`)
	h.kv[placedCacheKey] = []byte(`[]`)
	f.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_abc123/expire"] = [2]string{"200", `{}`}
	if res, _ := serve(actionReq("41", "cancel", owner)); res.Status != 200 {
		t.Fatalf("status %d %s", res.Status, res.Body)
	}
	if len(f.calls) != 1 || !strings.HasSuffix(f.calls[0].url, "/expire") {
		t.Errorf("session not expired first: %+v", f.calls)
	}
	if len(planSQLCalls(h, "SET status = 'cancelled'")) != 1 {
		t.Error("row not cancelled")
	}
	if _, ok := h.kv[placedCacheKey]; ok {
		t.Error("site cache not dropped")
	}
	// A session Stripe no longer knows (404) does not keep the hold.
	h, f = actionHost(t, `{"status":"held","comp":false,"payment_intent":"","refund_id":"","amount_minor":2900,"session_id":"cs_test_zzz999","kind":"category"}`)
	if res, _ := serve(actionReq("41", "cancel", owner)); res.Status != 200 || len(planSQLCalls(h, "SET status = 'cancelled'")) != 1 {
		t.Errorf("closed session: %d", res.Status)
	}
	_ = f
	if res, _ := serve(actionReq("41", "explode", owner)); res.Status != http.StatusNotFound {
		t.Errorf("unknown action = %d", res.Status)
	}
}

func TestPlacementCompIsActiveAndFree(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_plans p, lst_entries e"):
			return `{"title":"Front","kind":"site","scope_ids":[],"area_id":"","refs":[]}`, nil
		case c.sql == takeSlotSQL:
			return `{"id":52,"slot":1,"amount_minor":0,"currency":"GBP"}`, nil
		}
		return "null", nil
	}
	res, _ := serve(compReq(`{"plan_id":3,"scope_id":"site","entity_id":"p1"}`, owner))
	if res.Status != 200 {
		t.Fatalf("status %d %s", res.Status, res.Body)
	}
	take := planSQLCalls(h, "WITH p AS")
	if len(take) != 1 || take[0].args[3] != nil || take[0].args[4] != "active" || take[0].args[5] != true {
		t.Errorf("comp take = %+v", take)
	}
	for name, body := range map[string]string{
		"scope not for the plan": `{"plan_id":3,"scope_id":"cafes","entity_id":"p1"}`,
		"unknown key":            `{"plan_id":3,"scope_id":"site","entity_id":"p1","amount":5}`,
		"bad entity":             `{"plan_id":3,"scope_id":"site","entity_id":"a b"}`,
	} {
		if res, _ := serve(compReq(body, owner)); res.Status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, res.Status)
		}
	}
}

func TestPlacementCompFull(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM lst_plans p, lst_entries e") {
			return `{"title":"Front","kind":"site","scope_ids":[],"area_id":"","refs":[]}`, nil
		}
		return "null", nil
	}
	if res, _ := serve(compReq(`{"plan_id":3,"scope_id":"site","entity_id":"p1"}`, owner)); res.Status != http.StatusConflict {
		t.Errorf("full = %d, want 409", res.Status)
	}
}

func TestPlacementListShowsTestModeNotTheKey(t *testing.T) {
	for settings, want := range map[string]bool{
		stripeSettings: true,
		`{"stripe_secret_key":"sk_live_fakekey001","stripe_webhook_secret":"` + testStripeSecret + `"}`:                           false,
		`{"test_mode_note":false,"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`: false,
	} {
		h := newFakeHost(t)
		h.settings = settings
		h.answer = func(c call) (string, error) {
			return `{"rows":[],"total":0,"counts":{"active":0,"ending":0,"held":0},"revenue":[]}`, nil
		}
		res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/placements", User: owner, Query: url.Values{"status": {"ending"}}})
		if res.Status != 200 || strings.Contains(res.Body, "fakekey") || strings.Contains(res.Body, "whsec") {
			t.Fatalf("%d %s", res.Status, res.Body)
		}
		if got := strings.Contains(res.Body, `"test_mode":true`); got != want {
			t.Errorf("test_mode = %v, want %v for %s", got, want, settings)
		}
		if got := strings.Contains(res.Body, `"stripe_ready":true`); !got {
			t.Error("stripe_ready not true")
		}
		assertGuardWords(t, placementsAdminSQL)
	}
	h := newFakeHost(t)
	if res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/placements", User: owner, Query: url.Values{"status": {"x"}}}); res.Status != 400 || len(h.dbCalls()) != 0 {
		t.Errorf("bad status = %d", res.Status)
	}
}
