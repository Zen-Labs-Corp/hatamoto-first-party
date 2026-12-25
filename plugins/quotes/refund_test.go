package main

import (
	"net/http"
	"net/url"
	"testing"

	"hatamoto.dev/sdk"
)

const refundCell = `{"status":200,"body":"{\"id\":\"re_1Abc\"}"}`

func TestStripeRefund(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) { return refundCell, nil }
	id, err := stripeRefund(testStripeKey, "pi_123", 5000, "quotes-refund-7", deadline{})
	if err != nil || id != "re_1Abc" {
		t.Fatalf("refund = %q, %v", id, err)
	}
	a := h.fetches[0]
	headers, _ := a["headers"].(map[string]string)
	form, _ := url.ParseQuery(a["body"].(string))
	if a["url"] != "https://api.stripe.com/v1/refunds" || a["method"] != "POST" || headers["Idempotency-Key"] != "quotes-refund-7" ||
		headers["Authorization"] != "Bearer "+testStripeKey || form.Get("payment_intent") != "pi_123" || form.Get("amount") != "5000" {
		t.Errorf("call = %v form %v", a, form)
	}
	for name, c := range map[string]struct {
		pi     string
		amount int64
	}{"not an intent": {"cs_123", 5000}, "zero": {"pi_123", 0}, "too much": {"pi_123", maxTotalCents + 1}} {
		if _, err := stripeRefund(testStripeKey, c.pi, c.amount, "k", deadline{}); err != errProviderRefused {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(h.fetches) != 1 {
		t.Errorf("a refused refund reached Stripe: %d calls", len(h.fetches))
	}
	h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":"{\"id\":\"not-a-refund\"}"}`, nil }
	if _, err := stripeRefund(testStripeKey, "pi_123", 5000, "k", deadline{}); err != errProviderBadAnswer {
		t.Errorf("bad id: err = %v", err)
	}
}

func TestStripeExpireSession(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":"{}"}`, nil }
	if err := stripeExpireSession(testStripeKey, "cs_test_1", deadline{}); err != nil {
		t.Fatal(err)
	}
	if h.fetches[0]["url"] != "https://api.stripe.com/v1/checkout/sessions/cs_test_1/expire" {
		t.Errorf("url = %v", h.fetches[0]["url"])
	}
	if err := stripeExpireSession(testStripeKey, "pi_1", deadline{}); err != errProviderRefused {
		t.Errorf("not a session: err = %v", err)
	}
}

func refundHost(t *testing.T, payment string) (*fakeHost, *int) {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `"}`
	h.fetch = func(map[string]any) (string, error) { return refundCell, nil }
	saved := 0
	h.answer = func(c call) (string, error) {
		if c.sql == refundablePaymentSQL {
			return payment, nil
		}
		return "null", nil
	}
	h.affected = func(c call) int64 {
		if c.sql == markRefundedSQL {
			saved++
		}
		return 1
	}
	return h, &saved
}

func TestPaymentRefundRoute(t *testing.T) {
	post := func(u *sdk.HTTPUser) int {
		r := req(u, "7", "")
		r.Method, r.Pattern = "POST", "/admin/payments/{id}/refund"
		resp, _ := serve(r)
		return resp.Status
	}
	h, saved := refundHost(t, `{"payment_intent":"pi_123","amount_minor":5000,"refunded":false}`)
	if got := post(editor); got != http.StatusForbidden || len(h.fetches) != 0 {
		t.Errorf("editor = %d, %d fetches", got, len(h.fetches))
	}
	if got := post(owner); got != http.StatusOK || len(h.fetches) != 1 || *saved != 1 {
		t.Fatalf("owner = %d, %d fetches, %d saves", got, len(h.fetches), *saved)
	}
	if hdr, _ := h.fetches[0]["headers"].(map[string]string); hdr["Idempotency-Key"] != "quotes-refund-7" {
		t.Errorf("idempotency key = %v", hdr)
	}
	// Already refunded: ok, no second Stripe call.
	h, saved = refundHost(t, `{"payment_intent":"pi_123","amount_minor":5000,"refunded":true}`)
	if got := post(owner); got != http.StatusOK || len(h.fetches) != 0 || *saved != 0 {
		t.Errorf("repeat = %d, %d fetches, %d saves", got, len(h.fetches), *saved)
	}
	// Not a lost-date payment.
	h, _ = refundHost(t, "null")
	if got := post(owner); got != http.StatusNotFound || len(h.fetches) != 0 {
		t.Errorf("other payment = %d, %d fetches", got, len(h.fetches))
	}
	// Stripe down: nothing is stored.
	h, saved = refundHost(t, `{"payment_intent":"pi_123","amount_minor":5000,"refunded":false}`)
	h.fetch = func(map[string]any) (string, error) { return `{"status":500,"body":""}`, nil }
	if got := post(owner); got != http.StatusBadGateway || *saved != 0 {
		t.Errorf("stripe down = %d, %d saves", got, *saved)
	}
	// No payment intent stored: cannot refund from here.
	h, _ = refundHost(t, `{"payment_intent":"","amount_minor":5000,"refunded":false}`)
	if got := post(owner); got != http.StatusConflict || len(h.fetches) != 0 {
		t.Errorf("no intent = %d", got)
	}
}
