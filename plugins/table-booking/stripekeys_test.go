package main

import (
	"errors"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Stripe test-mode values that match the patterns of plugin.json.
const (
	testStripeKey    = "sk_test_abcdefghij12"
	testStripeSecret = "whsec_abcdefghij12"
)

// providerHost fakes settings.get and http.fetch and records the fetches.
type providerHost struct {
	settings string
	answers  map[string][2]string // "METHOD url" -> status, body
	calls    []fetchCall
}

type fetchCall struct {
	method, url string
	timeoutMS   int
}

func newProviderHost(t *testing.T) *providerHost {
	t.Helper()
	h := &providerHost{settings: "{}", answers: map[string][2]string{}}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(h.settings, out)
		case sdk.FnHTTPFetch:
			a, _ := args.(map[string]any)
			method, _ := a["method"].(string)
			url, _ := a["url"].(string)
			ms, _ := a["timeout_ms"].(int)
			h.calls = append(h.calls, fetchCall{method, url, ms})
			ans, ok := h.answers[method+" "+url]
			if !ok {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "no answer"}
			}
			return jsonInto(`{"status":`+ans[0]+`,"body":`+quoteJSON(ans[1])+`}`, out)
		}
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "unexpected " + fn}
	}
	return h
}

func quoteJSON(s string) string {
	b := []byte{'"'}
	for _, c := range []byte(s) {
		if c == '"' || c == '\\' {
			b = append(b, '\\')
		}
		b = append(b, c)
	}
	return string(append(b, '"'))
}

func TestLoadStripeKeys(t *testing.T) {
	h := newProviderHost(t)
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

func TestFetchOnlyReachesTheProviderHosts(t *testing.T) {
	h := newProviderHost(t)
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
	h := newProviderHost(t)
	setNow(t, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))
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
