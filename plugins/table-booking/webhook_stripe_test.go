package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// webhookAt signs body at ts with the test secret.
func webhookAt(body string, ts time.Time) sdk.HTTPRequest {
	t := strconv.FormatInt(ts.Unix(), 10)
	return sdk.HTTPRequest{
		Method: "POST", Pattern: "/stripe/webhook", Body: body,
		Headers: map[string]string{
			"content-type":     "application/json",
			"stripe-signature": "t=" + t + ",v1=" + sign(testStripeSecret, t, body),
		},
	}
}

func webhookReq(body string) sdk.HTTPRequest { return webhookAt(body, now()) }

func webhookHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = withKeys("{}")
	return h
}

func dbCalls(h *fakeHost) int { return len(h.calls) }

func TestWebhookRefusesBadRequests(t *testing.T) {
	h := webhookHost(t)
	body := `{"id":"evt_1","type":"charge.refunded"}`
	withType := func(ct string) sdk.HTTPRequest {
		r := webhookReq(body)
		if ct == "" {
			delete(r.Headers, "content-type")
		} else {
			r.Headers["content-type"] = ct
		}
		return r
	}
	b64 := webhookReq(body)
	b64.BodyB64 = "e30="
	cases := map[string]sdk.HTTPRequest{
		"no content type":    withType(""),
		"text content type":  withType("text/plain"),
		"form content type":  withType("application/x-www-form-urlencoded"),
		"base64 body":        b64,
		"empty body":         webhookReq(""),
		"body over 256 KiB":  webhookReq(`{"id":"` + strings.Repeat("a", maxWebhookBody) + `"}`),
		"not json":           webhookReq("not json"),
		"event id not valid": webhookReq(`{"id":"x_1","type":"charge.refunded"}`),
	}
	for name, r := range cases {
		if res := serveStripeWebhook(r); res.Status != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, res.Status)
		}
	}
	if n := dbCalls(h); n != 0 {
		t.Errorf("%d database calls for refused requests", n)
	}
	// JSON with a charset parameter is accepted by the shape check.
	r := webhookReq(`{"id":"evt_1","type":"unknown.type"}`)
	r.Headers["content-type"] = "application/json; charset=utf-8"
	if res := serveStripeWebhook(r); res.Status != http.StatusOK {
		t.Errorf("charset json: status %d", res.Status)
	}
}

func TestWebhookRefusesBadSignature(t *testing.T) {
	h := webhookHost(t)
	at := time.Unix(1800000000, 0)
	setNow(t, at)
	body := `{"id":"evt_1","type":"charge.refunded"}`
	stale := webhookAt(body, at.Add(-301*time.Second))
	wrong := webhookReq(body)
	wrong.Headers["stripe-signature"] = "t=" + strconv.FormatInt(at.Unix(), 10) + ",v1=" + sign("whsec_otherfake01", strconv.FormatInt(at.Unix(), 10), body)
	missing := webhookReq(body)
	delete(missing.Headers, "stripe-signature")
	for name, r := range map[string]sdk.HTTPRequest{"stale": stale, "wrong": wrong, "missing": missing} {
		res := serveStripeWebhook(r)
		if res.Status != http.StatusBadRequest || res.Body != `{"status":"bad signature"}` {
			t.Errorf("%s: %d %s", name, res.Status, res.Body)
		}
	}
	if n := dbCalls(h); n != 0 {
		t.Errorf("%d database calls for a bad signature", n)
	}
	// 300 s is still inside the tolerance.
	if res := serveStripeWebhook(webhookAt(`{"id":"evt_1","type":"unknown.type"}`, at.Add(-300*time.Second))); res.Status != http.StatusOK {
		t.Errorf("300 s old: status %d", res.Status)
	}
}

func TestWebhookNeedsBothKeys(t *testing.T) {
	for name, settings := range map[string]string{
		"no keys":   `{}`,
		"no secret": `{"stripe_webhook_secret":"` + fakeHook + `"}`,
		"no hook":   `{"stripe_secret_key":"` + fakeKey + `"}`,
	} {
		h := newFakeHost(t)
		h.settings = settings
		res := serveStripeWebhook(webhookReq(`{"id":"evt_1","type":"charge.refunded"}`))
		if res.Status != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d", name, res.Status)
		}
		if dbCalls(h) != 0 {
			t.Errorf("%s: wrote to the database", name)
		}
	}
}

func TestWebhookUnknownTypeIgnored(t *testing.T) {
	h := webhookHost(t)
	res := serveStripeWebhook(webhookReq(`{"id":"evt_1","type":"customer.created","data":{"object":{"id":"cus_1"}}}`))
	if res.Status != http.StatusOK || res.Body != `{"status":"ignored"}` {
		t.Errorf("%d %s", res.Status, res.Body)
	}
	if dbCalls(h) != 0 {
		t.Error("an unknown type touched the database")
	}
}

// TestWebhookRepliesStatusWordOnly: whatever fails, the body is one status word
// and nothing that Stripe sent, no key and no host text reaches a reply or a log.
func TestWebhookRepliesStatusWordOnly(t *testing.T) {
	h := webhookHost(t)
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "db says " + fakeKey + " " + fakeHook}
	}
	body := `{"id":"evt_secretmarker","type":"charge.refunded","data":{"object":{"payment_intent":"pi_secretmarker","amount_refunded":5}}}`
	res := serveStripeWebhook(webhookReq(body))
	if res.Status != http.StatusServiceUnavailable || res.Body != `{"status":"unavailable"}` {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	all := res.Body + strings.Join(h.logs, "\n")
	for _, secret := range []string{fakeKey, fakeHook, "secretmarker", "db says"} {
		if strings.Contains(all, secret) {
			t.Errorf("reply or log leaks %q", secret)
		}
	}
	if len(h.logs) == 0 {
		t.Error("a failed event must log its step")
	}
}
