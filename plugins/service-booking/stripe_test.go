package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Placeholder keys: obviously fake, shaped to pass the setting patterns.
const (
	testStripeKey    = "sk_test_abcdefghij12"
	testStripeSecret = "whsec_abcdefghij12"
)

// fetched is one http.fetch call the plugin made.
type fetched struct {
	method, url, body string
	headers           map[string]string
	timeoutMS         int
}

// provHost fakes http.fetch for the provider clients: the answer of a call is
// looked up by "METHOD url", every call is recorded.
type provHost struct {
	answers  map[string][2]string // "METHOD url" -> {status, body}
	netErr   error
	settings string
	calls    []fetched
}

func newProvHost(t *testing.T) *provHost {
	t.Helper()
	h := &provHost{answers: map[string][2]string{}, settings: "{}"}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(h.settings, out)
		case sdk.FnHTTPFetch:
			f := fetched{method: a["method"].(string), url: a["url"].(string), headers: a["headers"].(map[string]string), timeoutMS: a["timeout_ms"].(int)}
			f.body, _ = a["body"].(string)
			h.calls = append(h.calls, f)
			if h.netErr != nil {
				return h.netErr
			}
			ans, ok := h.answers[f.method+" "+f.url]
			if !ok {
				ans = [2]string{"404", `{"error":"` + testStripeKey + `"}`}
			}
			body, _ := json.Marshal(ans[1])
			return jsonInto(`{"status":`+ans[0]+`,"body":`+string(body)+`}`, out)
		}
		t.Errorf("unexpected host call %q", fn)
		return nil
	}
	return h
}

func testKeys() stripeKeys { return stripeKeys{Secret: testStripeKey, Hook: testStripeSecret} }

func sign(secret, ts, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "." + body))
	return hex.EncodeToString(m.Sum(nil))
}

func formOf(t *testing.T, f fetched) url.Values {
	t.Helper()
	v, err := url.ParseQuery(f.body)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestVerifyStripeSignature(t *testing.T) {
	at := time.Unix(1800000000, 0)
	ts := strconv.FormatInt(at.Unix(), 10)
	body := `{"id":"evt_1", "type":"checkout.session.completed"}` // whitespace matters: the raw body is signed
	good := sign(testStripeSecret, ts, body)
	other := sign("whsec_otherfake01", ts, body)
	cases := []struct {
		name, secret, header, body string
		at                         time.Time
		want                       bool
	}{
		{"valid", testStripeSecret, "t=" + ts + ",v1=" + good, body, at, true},
		{"one of several v1", testStripeSecret, "t=" + ts + ",v1=" + other + ",v1=" + good + ",v0=ab", body, at, true},
		{"edge of tolerance past", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(300 * time.Second), true},
		{"stale", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(301 * time.Second), false},
		{"too far ahead", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(-301 * time.Second), false},
		{"wrong secret", "whsec_otherfake01", "t=" + ts + ",v1=" + good, body, at, false},
		{"body changed", testStripeSecret, "t=" + ts + ",v1=" + good, strings.ReplaceAll(body, " ", ""), at, false},
		{"timestamp changed", testStripeSecret, "t=" + strconv.FormatInt(at.Unix()+1, 10) + ",v1=" + good, body, at, false},
		{"empty secret", "", "t=" + ts + ",v1=" + sign("", ts, body), body, at, false},
		{"empty header", testStripeSecret, "", body, at, false},
		{"no v1", testStripeSecret, "t=" + ts, body, at, false},
		{"only v0", testStripeSecret, "t=" + ts + ",v0=" + good, body, at, false},
		{"no t", testStripeSecret, "v1=" + good, body, at, false},
		{"two t", testStripeSecret, "t=" + ts + ",t=" + ts + ",v1=" + good, body, at, false},
		{"non-numeric t", testStripeSecret, "t=abc,v1=" + good, body, at, false},
		{"negative t", testStripeSecret, "t=-5,v1=" + good, body, at, false},
		{"v1 not hex", testStripeSecret, "t=" + ts + ",v1=zz" + good[2:], body, at, false},
		{"v1 truncated", testStripeSecret, "t=" + ts + ",v1=" + good[:62], body, at, false},
		{"nine v1", testStripeSecret, "t=" + ts + strings.Repeat(",v1="+other, 8) + ",v1=" + good, body, at, false},
		{"header too long", testStripeSecret, "t=" + ts + ",v1=" + good + ",x=" + strings.Repeat("a", 1024), body, at, false},
		{"garbage", testStripeSecret, "not a signature", body, at, false},
	}
	for _, c := range cases {
		if got := verifyStripeSignature(c.secret, c.header, c.body, c.at); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Whatever Stripe or the host says, the error is a fixed string with neither
// the key nor anything Stripe sent.
func TestStripeErrorsAreFixedStrings(t *testing.T) {
	h := newProvHost(t)
	secretBody := `{"error":{"message":"Invalid API Key provided: ` + testStripeKey + `"}}`
	cases := []struct {
		name   string
		answer [2]string
		netErr error
		want   error
	}{
		{"401", [2]string{"401", secretBody}, nil, errProviderAuth},
		{"403", [2]string{"403", secretBody}, nil, errProviderAuth},
		{"402", [2]string{"402", secretBody}, nil, errProviderRefused},
		{"429", [2]string{"429", secretBody}, nil, errProviderDown},
		{"500", [2]string{"500", secretBody}, nil, errProviderDown},
		{"not json", [2]string{"200", "<html>" + testStripeKey}, nil, errProviderBadAnswer},
		{"no id", [2]string{"200", `{"url":"https://checkout.stripe.com/x"}`}, nil, errProviderBadAnswer},
		{"network", [2]string{}, errors.New("dial tcp: " + testStripeKey), errProviderDown},
		{"host error", [2]string{}, &sdk.HostError{Code: sdk.ErrNotFound, Message: testStripeKey}, errProviderDown},
	}
	for _, c := range cases {
		h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = c.answer
		h.netErr = c.netErr
		_, _, err := stripeCreateSession(testKeys(), sessionIn{Mode: "payment", Kind: "deposit", Ref: "ref", Currency: "EUR", Amount: 100}, deadline{})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
			continue
		}
		if strings.Contains(err.Error(), testStripeKey) || strings.Contains(err.Error(), "sk_") {
			t.Errorf("%s: error carries the key: %v", c.name, err)
		}
	}
	if _, _, err := stripeCreateSession(stripeKeys{}, sessionIn{Mode: "payment"}, deadline{}); !errors.Is(err, errProviderRefused) {
		t.Errorf("no key: %v", err)
	}
}

func TestFetchOnlyReachesTheProviderHosts(t *testing.T) {
	h := newProvHost(t)
	for _, u := range []string{
		"http://api.stripe.com/v1/x", "https://evil.example.org/v1/x", "https://api.stripe.com.evil.example.org/x",
		"https://api.stripe.com:8443/x", "https://user@api.stripe.com/x", "/v1/x", "",
	} {
		if _, _, err := fetchJSON("GET", u, nil, "", deadline{}); !errors.Is(err, errProviderRefused) {
			t.Errorf("%q: %v", u, err)
		}
	}
	if len(h.calls) != 0 {
		t.Fatalf("%d calls reached the host", len(h.calls))
	}
}

func TestFetchHonoursTheDeadline(t *testing.T) {
	h := newProvHost(t)
	u := stripeAPI + "/v1/x"
	if _, _, err := fetchJSON("GET", u, nil, "", newDeadline(1000*time.Millisecond)); !errors.Is(err, errNoTime) {
		t.Fatalf("1000 ms left: %v", err)
	}
	if len(h.calls) != 0 {
		t.Fatal("a call was made with too little time left")
	}
	h.answers["GET "+u] = [2]string{"200", "{}"}
	if _, _, err := fetchJSON("GET", u, nil, "", newDeadline(2500*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if h.calls[0].timeoutMS != 2500 {
		t.Fatalf("timeout %d", h.calls[0].timeoutMS)
	}
}

func TestCheckoutURLOK(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://checkout.stripe.com/c/pay/cs_test_1#frag":  true,
		"http://checkout.stripe.com/c/pay":                  false,
		"https://checkout.stripe.com:444/c":                 false,
		"https://user:pw@checkout.stripe.com/c":             false,
		"https://checkout.stripe.com@evil.example.org/c":    false,
		"https://evil.example.org/checkout.stripe.com":      false,
		"https://checkout.stripe.com.evil.example.org/c":    false,
		"https://api.stripe.com/v1":                         false,
		"//checkout.stripe.com/c":                           false,
		"javascript:alert(1)":                               false,
		"https:checkout.stripe.com":                         false,
		"/book/confirmed?t=x":                               false,
		"":                                                  false,
		"https://checkout.stripe.com%2f@evil.example.org/c": false,
		" https://checkout.stripe.com/c":                    false,
	} {
		if got := checkoutURLOK(raw); got != want {
			t.Errorf("checkoutURLOK(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestSetupSessionForm(t *testing.T) {
	h := newProvHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`}
	exp := now().Add(31 * time.Minute)
	id, u, err := stripeCreateSession(testKeys(), sessionIn{
		Mode: "setup", Kind: "card", Ref: "ABCD2345", Customer: "cus_1", Submit: "A 20.00 EUR fee.",
		Success: "https://example.org/ok", Cancel: "https://example.org/no", ExpiresAt: exp, Idem: "sbk-card-7-0",
	}, deadline{})
	if err != nil || id != "cs_test_1" || !checkoutURLOK(u) {
		t.Fatalf("%q %q %v", id, u, err)
	}
	f := h.calls[0]
	if f.headers["Idempotency-Key"] != "sbk-card-7-0" || f.headers["Authorization"] != "Bearer "+testStripeKey {
		t.Errorf("headers %v", f.headers)
	}
	got := formOf(t, f)
	want := map[string]string{
		"mode": "setup", "customer": "cus_1", "payment_method_types[0]": "card", "client_reference_id": "ABCD2345",
		"metadata[sbk_kind]": "card", "metadata[sbk_ref]": "ABCD2345", "setup_intent_data[metadata][sbk_ref]": "ABCD2345",
		"custom_text[submit][message]": "A 20.00 EUR fee.", "success_url": "https://example.org/ok",
		"cancel_url": "https://example.org/no", "expires_at": strconv.FormatInt(exp.Unix(), 10), "locale": "auto",
	}
	for k, v := range want {
		if got.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, got.Get(k), v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("form has %d keys, want %d: %v", len(got), len(want), got)
	}
	for k := range got {
		if strings.Contains(k, "email") || strings.Contains(k, "line_items") {
			t.Errorf("unexpected key %s", k)
		}
	}
}

func TestPaymentSessionFormHasNoEmail(t *testing.T) {
	h := newProvHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_2","url":"https://checkout.stripe.com/c/pay/cs_test_2"}`}
	_, _, err := stripeCreateSession(testKeys(), sessionIn{Mode: "payment", Kind: "deposit", Ref: "ABCD2345", Amount: 3000, Currency: "EUR", Label: "Deposit, booking ABCD2345", ExpiresAt: now().Add(time.Hour)}, deadline{})
	if err != nil {
		t.Fatal(err)
	}
	got := formOf(t, h.calls[0])
	if got.Get("line_items[0][price_data][unit_amount]") != "3000" || got.Get("line_items[0][price_data][currency]") != "eur" || got.Get("mode") != "payment" {
		t.Errorf("form %v", got)
	}
	for k := range got {
		if strings.Contains(k, "email") {
			t.Errorf("unexpected key %s", k)
		}
	}
}

func TestOffSession402Decoded(t *testing.T) {
	h := newProvHost(t)
	const path = "POST https://api.stripe.com/v1/payment_intents"
	h.answers[path] = [2]string{"402", `{"error":{"code":"authentication_required","message":"` + testStripeKey + `","payment_intent":{"id":"pi_3abc"}}}`}
	pi, status, dec, err := stripeChargeOffSession(testKeys(), "cus_1", "pm_1", 2000, "EUR", "ABCD2345", "sbk-fee-7-0", deadline{})
	if !errors.Is(err, errProviderRefused) || dec.Code != "authentication_required" || dec.IntentID != "pi_3abc" || pi != "" || status != "" {
		t.Fatalf("%q %q %+v %v", pi, status, dec, err)
	}
	got := formOf(t, h.calls[0])
	if got.Get("off_session") != "true" || got.Get("confirm") != "true" || got.Get("amount") != "2000" || got.Get("currency") != "eur" || got.Get("metadata[sbk_kind]") != "fee" {
		t.Errorf("form %v", got)
	}
	// A garbage body gives a fixed error and an empty decline.
	h.answers[path] = [2]string{"402", `<html>` + testStripeKey}
	_, _, dec, err = stripeChargeOffSession(testKeys(), "cus_1", "pm_1", 2000, "EUR", "ABCD2345", "sbk-fee-7-1", deadline{})
	if !errors.Is(err, errProviderRefused) || dec != (stripeDecline{}) || strings.Contains(err.Error(), "sk_") {
		t.Errorf("garbage: %+v %v", dec, err)
	}
	// A hostile intent id never gets through.
	h.answers[path] = [2]string{"402", `{"error":{"code":"card_declined","payment_intent":{"id":"pi_1/../x"}}}`}
	_, _, dec, _ = stripeChargeOffSession(testKeys(), "cus_1", "pm_1", 2000, "EUR", "ABCD2345", "sbk-fee-7-2", deadline{})
	if dec.Code != "card_declined" || dec.IntentID != "" {
		t.Errorf("hostile id: %+v", dec)
	}
	// 200 requires_action is returned as a status.
	h.answers[path] = [2]string{"200", `{"id":"pi_3def","status":"requires_action"}`}
	pi, status, _, err = stripeChargeOffSession(testKeys(), "cus_1", "pm_1", 2000, "EUR", "ABCD2345", "sbk-fee-7-3", deadline{})
	if err != nil || pi != "pi_3def" || status != "requires_action" {
		t.Errorf("%q %q %v", pi, status, err)
	}
}

func TestSetupIntentAndRefund(t *testing.T) {
	h := newProvHost(t)
	h.answers["GET https://api.stripe.com/v1/setup_intents/seti_1"] = [2]string{"200", `{"status":"succeeded","customer":"cus_1","payment_method":"pm_1"}`}
	pm, cus, st, err := stripeGetSetupIntent(testKeys(), "seti_1", deadline{})
	if err != nil || pm != "pm_1" || cus != "cus_1" || st != "succeeded" {
		t.Fatalf("%q %q %q %v", pm, cus, st, err)
	}
	if _, _, _, err := stripeGetSetupIntent(testKeys(), "seti_1/../x", deadline{}); !errors.Is(err, errProviderRefused) {
		t.Errorf("bad id: %v", err)
	}
	h.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_1"}`}
	if id, err := stripeRefund(testKeys(), "pi_1", 500, "sbk-refund-3-0", deadline{}); err != nil || id != "re_1" {
		t.Fatalf("%q %v", id, err)
	}
	if _, err := stripeRefund(testKeys(), "pi_1", 0, "k", deadline{}); !errors.Is(err, errProviderRefused) {
		t.Errorf("zero refund: %v", err)
	}
	h.answers["POST https://api.stripe.com/v1/customers"] = [2]string{"200", `{"id":"cus_9"}`}
	if id, err := stripeCreateCustomer(testKeys(), "ABCD2345", "sbk-customer-7-0", deadline{}); err != nil || id != "cus_9" {
		t.Fatalf("%q %v", id, err)
	}
	got := formOf(t, h.calls[len(h.calls)-1])
	if len(got) != 1 || got.Get("metadata[sbk_ref]") != "ABCD2345" {
		t.Errorf("customer form %v", got)
	}
}

func TestIdemKeyFormat(t *testing.T) {
	if got := idemKey("deposit", 42, 0); got != "sbk-deposit-42-0" {
		t.Errorf("%q", got)
	}
	if got := idemKey("refund", 7, 3); got != "sbk-refund-7-3" {
		t.Errorf("%q", got)
	}
}

func TestLoadStripeKeys(t *testing.T) {
	h := newProvHost(t)
	cases := []struct {
		name, settings string
		ready, test    bool
	}{
		{"both", `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`, true, true},
		{"live key", `{"stripe_secret_key":"sk_live_abcdefghij12","stripe_webhook_secret":"` + testStripeSecret + `"}`, true, false},
		{"restricted test key", `{"stripe_secret_key":"rk_test_abcdefghij12","stripe_webhook_secret":"` + testStripeSecret + `"}`, true, true},
		{"no hook", `{"stripe_secret_key":"` + testStripeKey + `"}`, false, true},
		{"no key", `{"stripe_webhook_secret":"` + testStripeSecret + `"}`, false, false},
		{"malformed key", `{"stripe_secret_key":"sk_test_short","stripe_webhook_secret":"` + testStripeSecret + `"}`, false, false},
		{"malformed hook", `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"whsec_x"}`, false, true},
		{"empty", `{}`, false, false},
		{"not json", `[1]`, false, false},
	}
	for _, c := range cases {
		h.settings = c.settings
		k := loadStripeKeys()
		if k.ready() != c.ready || k.testMode() != c.test {
			t.Errorf("%s: ready %v test %v, want %v %v", c.name, k.ready(), k.testMode(), c.ready, c.test)
		}
	}
	callHost = func(fn string, args, out any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: testStripeKey}
	}
	if k := loadStripeKeys(); k != (stripeKeys{}) {
		t.Errorf("host error gave %+v", k)
	}
}

// The payment session takes cards only: a delayed-notification method would
// pay after the hold lapsed, and nothing would confirm or refund it.
func TestPaymentSessionCardOnly(t *testing.T) {
	h := newProvHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`}
	_, _, err := stripeCreateSession(testKeys(), sessionIn{
		Mode: "payment", Kind: "deposit", Ref: "ABCD2345", Amount: 2000, Currency: "EUR", Label: "Deposit",
		Success: "https://example.org/ok", Cancel: "https://example.org/no", ExpiresAt: now().Add(31 * time.Minute), Idem: "sbk-deposit-7-0",
	}, deadline{})
	if err != nil {
		t.Fatal(err)
	}
	if got := formOf(t, h.calls[0]).Get("payment_method_types[0]"); got != "card" {
		t.Errorf("payment_method_types[0] = %q", got)
	}
}
