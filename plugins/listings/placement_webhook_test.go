package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func sessionEvent(id, typ, status string, amount int64, currency string) string {
	return sessionEventFor(41, id, typ, status, amount, currency)
}

func sessionEventFor(placement int64, id, typ, status string, amount int64, currency string) string {
	b, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": map[string]any{"object": map[string]any{
		"id": "cs_test_s" + strconv.FormatInt(placement, 10), "client_reference_id": "lst-" + strconv.FormatInt(placement, 10), "payment_status": status,
		"amount_total": amount, "currency": currency, "payment_intent": "pi_test_abc123"}}})
	return string(b)
}

func webhookReq(body, sig string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Pattern: "/stripe/webhook", Body: body,
		Headers: map[string]string{"Content-Type": "application/json", "Stripe-Signature": sig}}
}

func signedWebhook(body string) sdk.HTTPRequest {
	return webhookReq(body, sign(testStripeSecret, now(), body))
}

// webhookHost answers a held placement 41 (2900 GBP, kind category).
func webhookHost(t *testing.T, seen bool) *fakeHost {
	h := newFakeHost(t)
	h.settings = stripeSettings
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_stripe_events"):
			return mustJSON(seen), nil
		case strings.Contains(c.sql, "FROM lst_placements x JOIN"):
			return `{"id":41,"status":"held","amount_minor":2900,"currency":"GBP","kind":"site"}`, nil
		}
		return "null", nil
	}
	return h
}

func replyStatus(t *testing.T, r sdk.HTTPResponse) (int, string) {
	t.Helper()
	var b map[string]string
	if err := json.Unmarshal([]byte(r.Body), &b); err != nil || len(b) != 1 {
		t.Fatalf("reply %q is not a single status word", r.Body)
	}
	return r.Status, b["status"]
}

func writes(h *fakeHost) []call {
	var out []call
	for _, c := range h.dbCalls() {
		if !strings.HasPrefix(strings.TrimSpace(c.sql), "SELECT") {
			out = append(out, c)
		}
	}
	return out
}

func TestWebhookRefusesForgedAndStale(t *testing.T) {
	body := sessionEvent("evt_1", "checkout.session.completed", "paid", 2900, "gbp")
	for name, req := range map[string]sdk.HTTPRequest{
		"forged":    webhookReq(body, sign("whsec_otherother1", now(), body)),
		"stale":     webhookReq(body, sign(testStripeSecret, now().Add(-10*60*1e9), body)),
		"no header": webhookReq(body, ""),
		"tampered":  webhookReq(body+" ", sign(testStripeSecret, now(), body)),
	} {
		h := webhookHost(t, false)
		if code, word := replyStatus(t, serveStripeWebhook(req)); code != http.StatusBadRequest || word != "bad signature" {
			t.Errorf("%s: %d %q, want 400 bad signature", name, code, word)
		}
		if len(h.dbCalls()) != 0 {
			t.Errorf("%s: a bad signature reached the database", name)
		}
	}
	h := webhookHost(t, false)
	h.settings = `{}`
	if code, _ := replyStatus(t, serveStripeWebhook(signedWebhook(body))); code != http.StatusBadRequest || len(h.dbCalls()) != 0 {
		t.Errorf("no keys: %d", code)
	}
}

func TestWebhookReplayChangesNothing(t *testing.T) {
	h := webhookHost(t, true)
	code, word := replyStatus(t, serveStripeWebhook(signedWebhook(sessionEvent("evt_1", "checkout.session.completed", "paid", 2900, "gbp"))))
	if code != 200 || word != "duplicate" || len(writes(h)) != 0 {
		t.Errorf("%d %q writes %d", code, word, len(writes(h)))
	}
}

func TestWebhookAmountMustMatchOurRow(t *testing.T) {
	for name, ev := range map[string]string{
		"amount":   sessionEvent("evt_2", "checkout.session.completed", "paid", 1, "gbp"),
		"currency": sessionEvent("evt_3", "checkout.session.completed", "paid", 2900, "usd"),
	} {
		h := webhookHost(t, false)
		_, word := replyStatus(t, serveStripeWebhook(signedWebhook(ev)))
		if word != "mismatch" || len(planSQLCalls(h, "SET status = 'active'")) != 0 {
			t.Errorf("%s: %q activated or not flagged", name, word)
		}
		if m := planSQLCalls(h, "SET payment_intent"); len(m) != 1 || m[0].args[1] != "pi_test_abc123" {
			t.Errorf("%s: intent not kept for refund: %+v", name, m)
		}
	}
}

func TestWebhookActivatesWithRowValues(t *testing.T) {
	h := webhookHost(t, false)
	code, word := replyStatus(t, serveStripeWebhook(signedWebhook(sessionEvent("evt_4", "checkout.session.completed", "paid", 2900, "gbp"))))
	if code != 200 || word != "activated" {
		t.Fatalf("%d %q", code, word)
	}
	act := planSQLCalls(h, "SET status = 'active'")
	if len(act) != 1 || act[0].args[0] != float64(41) && act[0].args[0] != int64(41) || act[0].args[1] != stamp(now()) || act[0].args[2] != "pi_test_abc123" {
		t.Fatalf("activation = %+v", act)
	}
	assertGuardWords(t, act[0].sql)
	if ev := planSQLCalls(h, "INSERT INTO lst_stripe_events"); len(ev) != 1 || ev[0].args[0] != "evt_4" {
		t.Errorf("event not recorded once: %+v", ev)
	}
	if !strings.Contains(act[0].sql, "status = 'held'") {
		t.Error("activation is not guarded by the held status")
	}
}

func TestWebhookEndedSessionsAndIgnored(t *testing.T) {
	h := webhookHost(t, false)
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(sessionEvent("evt_5", "checkout.session.expired", "unpaid", 0, "gbp")))); word != "cancelled" {
		t.Errorf("expired: %q", word)
	}
	if len(planSQLCalls(h, "SET status = 'cancelled'")) != 1 {
		t.Error("expired session did not cancel the hold")
	}
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(`{"id":"evt_6","type":"charge.refunded","data":{"object":{}}}`))); word != "ignored" {
		t.Errorf("unknown type: %q", word)
	}
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(sessionEvent("evt_7", "checkout.session.completed", "unpaid", 2900, "gbp")))); word != "pending" {
		t.Errorf("unpaid: %q", word)
	}
	if code, _ := replyStatus(t, serveStripeWebhook(signedWebhook(`{"id":"nope","type":"checkout.session.expired"}`))); code != 400 {
		t.Errorf("bad event id: %d", code)
	}
	for _, l := range h.logs {
		if strings.Contains(l, testStripeSecret) || strings.Contains(l, "pi_test") {
			t.Errorf("log leaks: %q", l)
		}
	}
}

func TestWebhookBodyChecks(t *testing.T) {
	newFakeHost(t)
	for name, r := range map[string]sdk.HTTPRequest{
		"empty":     {Method: "POST", Headers: map[string]string{"content-type": "application/json"}},
		"not json":  {Method: "POST", Body: "x", Headers: map[string]string{"content-type": "text/plain"}},
		"too large": {Method: "POST", Body: strings.Repeat("x", maxWebhookBody+1), Headers: map[string]string{"content-type": "application/json"}},
		"base64":    {Method: "POST", Body: "x", BodyB64: "eA==", Headers: map[string]string{"content-type": "application/json"}},
	} {
		if code, _ := replyStatus(t, serveStripeWebhook(r)); code != 400 {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
}
