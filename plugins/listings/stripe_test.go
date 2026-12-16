package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testSession() sessionIn {
	return sessionIn{
		PlacementID: 7, Title: "Featured spot", AmountMinor: 4900, Currency: "GBP",
		SuccessURL: "https://example.test/p/listings/checkout/return?p=7", CancelURL: "https://example.test/p/listings/checkout/return?p=7&x=1",
		ExpiresAt: time.Date(2027, 1, 1, 13, 0, 0, 0, time.UTC),
	}
}

func TestStripeCreateSession(t *testing.T) {
	_, f := stripeHost(t)
	f.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_abc123","url":"https://checkout.stripe.com/c/pay/cs_test_abc123"}`}
	id, page, err := stripeCreateSession(testStripeKey, testSession(), stripeDeadline{})
	if err != nil || id != "cs_test_abc123" || page != "https://checkout.stripe.com/c/pay/cs_test_abc123" {
		t.Fatalf("got %q %q %v", id, page, err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("%d calls", len(f.calls))
	}
	c := f.calls[0]
	form := c.form()
	for k, want := range map[string]string{
		"mode": "payment", "line_items[0][price_data][currency]": "gbp", "line_items[0][price_data][unit_amount]": "4900",
		"line_items[0][price_data][product_data][name]": "Featured spot", "line_items[0][quantity]": "1",
		"adaptive_pricing[enabled]": "false", "client_reference_id": "lst-7", "metadata[placement_id]": "7",
		"expires_at": strconv.FormatInt(testSession().ExpiresAt.Unix(), 10),
	} {
		if form.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, form.Get(k), want)
		}
	}
	for k := range form {
		if strings.Contains(k, "card") || strings.Contains(k, "payment_method") {
			t.Errorf("card field %s", k)
		}
	}
	if c.headers["Authorization"] != "Bearer "+testStripeKey || !strings.HasPrefix(c.headers["Idempotency-Key"], "lst-session-7-") {
		t.Errorf("headers = %v", c.headers)
	}
	if c.timeoutMS != stripeCallMS {
		t.Errorf("timeout %d", c.timeoutMS)
	}
}

func TestStripeErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		body   string
		trunc  bool
		want   error
	}{
		{"5xx", "503", `{}`, false, errStripeDown},
		{"429", "429", `{}`, false, errStripeDown},
		{"400", "400", `{"error":"x"}`, false, errStripeRefused},
		{"truncated", "200", `{"id":"cs_test_abc123"`, true, errStripeDown},
		{"bad json", "200", `nope`, false, errStripeAnswer},
		{"bad host", "200", `{"id":"cs_test_abc123","url":"https://evil.test/pay"}`, false, errStripeAnswer},
		{"bad id", "200", `{"id":"a/b","url":"https://checkout.stripe.com/x"}`, false, errStripeAnswer},
	} {
		_, f := stripeHost(t)
		f.truncated = tc.trunc
		f.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{tc.status, tc.body}
		_, _, err := stripeCreateSession(testStripeKey, testSession(), stripeDeadline{})
		if err != tc.want {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), testStripeKey) {
			t.Errorf("%s: error holds the key", tc.name)
		}
	}
}

func TestStripeCallRefusals(t *testing.T) {
	_, f := stripeHost(t)
	in := testSession()
	in.AmountMinor = 0
	if _, _, err := stripeCreateSession(testStripeKey, in, stripeDeadline{}); err != errStripeRefused {
		t.Errorf("zero amount: %v", err)
	}
	if _, _, err := stripeCreateSession("", testSession(), stripeDeadline{}); err != errStripeRefused {
		t.Errorf("no key: %v", err)
	}
	if _, _, err := stripeCreateSession(testStripeKey, testSession(), stripeDeadline(now().Add(time.Second))); err != errStripeNoTime {
		t.Errorf("no time: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("%d calls made", len(f.calls))
	}
}

func TestStripeExpireSession(t *testing.T) {
	_, f := stripeHost(t)
	f.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_abc123/expire"] = [2]string{"200", `{}`}
	if err := stripeExpireSession(testStripeKey, "cs_test_abc123", stripeDeadline{}); err != nil {
		t.Fatal(err)
	}
	if err := stripeExpireSession(testStripeKey, "../x", stripeDeadline{}); err != errStripeRefused || len(f.calls) != 1 {
		t.Errorf("bad id: %v, %d calls", err, len(f.calls))
	}
}

func TestStripeRefund(t *testing.T) {
	_, f := stripeHost(t)
	f.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_test_1"}`}
	id, err := stripeRefund(testStripeKey, "pi_test_123", 4900, "lst-refund-7", stripeDeadline{})
	if err != nil || id != "re_test_1" {
		t.Fatalf("got %q %v", id, err)
	}
	c := f.calls[0]
	if c.form().Get("payment_intent") != "pi_test_123" || c.form().Get("amount") != "4900" || c.headers["Idempotency-Key"] != "lst-refund-7" {
		t.Errorf("call = %+v", c)
	}
	for _, bad := range []struct {
		pi  string
		amt int64
	}{{"pi/../x", 100}, {"", 100}, {"pi_test_123", 0}} {
		if _, err := stripeRefund(testStripeKey, bad.pi, bad.amt, "k", stripeDeadline{}); err != errStripeRefused {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if len(f.calls) != 1 {
		t.Errorf("%d calls, bad input must not fetch", len(f.calls))
	}
}

func sign(secret string, at time.Time, body string) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "." + body))
	return "t=" + ts + ",v1=" + hex.EncodeToString(m.Sum(nil))
}

func TestVerifyStripeSignature(t *testing.T) {
	at := now()
	body := `{"id":"evt_1"}`
	good := sign(testStripeSecret, at, body)
	if !verifyStripeSignature(testStripeSecret, good, body, at) {
		t.Error("valid signature refused")
	}
	if verifyStripeSignature("whsec_otherother1", good, body, at) {
		t.Error("wrong secret accepted")
	}
	if verifyStripeSignature(testStripeSecret, good, body+" ", at) {
		t.Error("changed body accepted")
	}
	if verifyStripeSignature(testStripeSecret, sign(testStripeSecret, at.Add(-6*time.Minute), body), body, at) {
		t.Error("stale timestamp accepted")
	}
	if verifyStripeSignature(testStripeSecret, "t="+strconv.FormatInt(at.Unix(), 10), body, at) {
		t.Error("missing v1 accepted")
	}
	if verifyStripeSignature("", good, body, at) || verifyStripeSignature(testStripeSecret, "", body, at) {
		t.Error("empty input accepted")
	}
	multi := good + ",v1=" + strings.Repeat("0", 64)
	if !verifyStripeSignature(testStripeSecret, multi, body, at) {
		t.Error("one valid among several v1 refused")
	}
	if verifyStripeSignature(testStripeSecret, good+",t=1", body, at) {
		t.Error("repeated timestamp accepted")
	}
	if verifyStripeSignature(testStripeSecret, strings.Repeat("a", 2000), body, at) {
		t.Error("oversized header accepted")
	}
}

func TestCheckoutURLOK(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://checkout.stripe.com/c/pay/x": true, "http://checkout.stripe.com/x": false,
		"https://evil.test/x": false, "https://u:p@checkout.stripe.com/x": false,
		"https://checkout.stripe.com:8443/x": false, "": false,
	} {
		if checkoutURLOK(raw) != want {
			t.Errorf("checkoutURLOK(%q) = %v", raw, !want)
		}
	}
}
