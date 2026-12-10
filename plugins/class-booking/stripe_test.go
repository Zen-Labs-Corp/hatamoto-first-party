package main

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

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
		{"edge past", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(300 * time.Second), true},
		{"edge future", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(-300 * time.Second), true},
		{"stale", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(301 * time.Second), false},
		{"future", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(-301 * time.Second), false},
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
		{"v1 empty", testStripeSecret, "t=" + ts + ",v1=", body, at, false},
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

func TestStripeCallShape(t *testing.T) {
	newFakeHost(t)
	f := useStripe(t)
	f.answers["POST https://api.stripe.com/v1/things"] = [2]string{"200", `{"id":"th_1"}`}
	var out struct {
		ID string `json:"id"`
	}
	form := url.Values{"a": {"b c"}}
	if err := stripeCall(testStripeConfig(), "POST", "/v1/things", form, "idem-1", newDeadline(6*time.Second), &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != "th_1" || len(f.calls) != 1 {
		t.Fatalf("out %+v, %d calls", out, len(f.calls))
	}
	c := f.calls[0]
	if c.headers["Authorization"] != "Bearer "+testStripeKey || c.headers["Idempotency-Key"] != "idem-1" ||
		c.headers["Content-Type"] != "application/x-www-form-urlencoded" {
		t.Errorf("headers %v", c.headers)
	}
	if c.body != form.Encode() || c.timeoutMS <= 0 || c.timeoutMS > 4000 {
		t.Errorf("body %q timeout %d", c.body, c.timeoutMS)
	}
	if err := stripeCall(stripeConfig{}, "GET", "/v1/things", nil, "", deadline{}, nil); !errors.Is(err, errProviderRefused) || len(f.calls) != 1 {
		t.Errorf("no key: %v, %d calls", err, len(f.calls))
	}
}

// Whatever Stripe or the host says, the error is a fixed string with neither
// the key nor anything Stripe sent.
func TestStripeErrorsAreFixedStrings(t *testing.T) {
	h := newFakeHost(t)
	f := useStripe(t)
	secretBody := `{"error":{"message":"Invalid API Key provided: ` + testStripeKey + `"}}`
	cases := []struct {
		name   string
		answer [2]string
		netErr error
		want   error
	}{
		{"401", [2]string{"401", secretBody}, nil, errProviderRefused},
		{"402", [2]string{"402", secretBody}, nil, errProviderRefused},
		{"429", [2]string{"429", secretBody}, nil, errProviderDown},
		{"500", [2]string{"500", secretBody}, nil, errProviderDown},
		{"not json", [2]string{"200", "<html>" + testStripeKey}, nil, errProviderBadAnswer},
		{"network", [2]string{}, errors.New("dial tcp: " + testStripeKey), errProviderDown},
		{"host error", [2]string{}, &sdk.HostError{Code: sdk.ErrNotFound, Message: testStripeKey}, errProviderDown},
	}
	for _, c := range cases {
		f.answers["POST https://api.stripe.com/v1/x"] = c.answer
		f.netErr = c.netErr
		var out struct{}
		err := stripeCall(testStripeConfig(), "POST", "/v1/x", url.Values{}, "", deadline{}, &out)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
			continue
		}
		if strings.Contains(err.Error(), testStripeKey) || strings.Contains(err.Error(), "sk_") {
			t.Errorf("%s: error carries the key: %v", c.name, err)
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, testStripeKey) {
			t.Errorf("log carries the key: %s", l)
		}
	}
}

// TestSecretNeverLeaves: an unknown URL answers 404 with the key in its body;
// the error and the config's printed forms stay clean.
func TestSecretNeverLeaves(t *testing.T) {
	newFakeHost(t)
	useStripe(t) // unknown URL -> 404 whose body holds the key
	err := stripeCall(testStripeConfig(), "GET", "/v1/unknown", nil, "", deadline{}, nil)
	if err == nil || strings.Contains(err.Error(), "fakekey") {
		t.Fatalf("err = %v", err)
	}
	if s := testStripeConfig().String(); strings.Contains(s, "fakekey") || strings.Contains(s, "fakehook") {
		t.Errorf("String = %q", s)
	}
}

func TestTruncatedAnswerIsAnError(t *testing.T) {
	newFakeHost(t)
	callHost = func(fn string, args, out any) error {
		return jsonInto(`{"status":200,"body":"{}","truncated":true}`, out)
	}
	if err := stripeCall(testStripeConfig(), "GET", "/v1/x", nil, "", deadline{}, &struct{}{}); !errors.Is(err, errProviderBadAnswer) {
		t.Fatalf("%v", err)
	}
}

func TestFetchHonoursTheDeadline(t *testing.T) {
	newFakeHost(t)
	f := useStripe(t)
	u := stripeAPI + "/v1/x"
	if _, _, err := fetchJSON("GET", u, nil, "", newDeadline(1000*time.Millisecond)); !errors.Is(err, errNoTime) || len(f.calls) != 0 {
		t.Fatalf("1000 ms left: %v, %d calls", err, len(f.calls))
	}
	f.answers["GET "+u] = [2]string{"200", "{}"}
	if _, _, err := fetchJSON("GET", u, nil, "", newDeadline(2500*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fetchJSON("GET", u, nil, "", newDeadline(9*time.Second)); err != nil {
		t.Fatal(err)
	}
	if f.calls[0].timeoutMS > 2500 || f.calls[1].timeoutMS != 4000 {
		t.Fatalf("timeouts %d %d", f.calls[0].timeoutMS, f.calls[1].timeoutMS)
	}
}

func TestFetchOnlyApiStripe(t *testing.T) {
	newFakeHost(t)
	f := useStripe(t)
	for _, u := range []string{
		"http://api.stripe.com/v1/x", "https://evil.example.test/v1/x", "https://api.stripe.com.evil.example.test/x",
		"https://api.stripe.com:8443/x", "https://user@api.stripe.com/x", "https://checkout.stripe.com/x", "/v1/x", "",
	} {
		if _, _, err := fetchJSON("GET", u, nil, "", deadline{}); !errors.Is(err, errProviderRefused) {
			t.Errorf("%q: %v", u, err)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("%d calls reached the host", len(f.calls))
	}
}

func TestCheckoutURLOK(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://checkout.stripe.com/c/pay/cs_test_1#frag":  true,
		"http://checkout.stripe.com/c/pay":                  false,
		"https://checkout.stripe.com:444/c":                 false,
		"https://user:pw@checkout.stripe.com/c":             false,
		"https://checkout.stripe.com@evil.example.test/c":   false,
		"https://evil.example.test/checkout.stripe.com":     false,
		"https://checkout.stripe.com.evil.example.test/c":   false,
		"https://billing.stripe.com/p/session/x":            false,
		"https://api.stripe.com/v1":                         false,
		"//checkout.stripe.com/c":                           false,
		"javascript:alert(1)":                               false,
		"https:checkout.stripe.com":                         false,
		"":                                                  false,
		" https://checkout.stripe.com/c":                    false,
		"https://checkout.stripe.com%2f@evil.example.test/": false,
	} {
		if got := checkoutURLOK(raw); got != want {
			t.Errorf("checkoutURLOK(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestPortalURLOK(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://billing.stripe.com/p/session/test_1":  true,
		"http://billing.stripe.com/p/session/x":        false,
		"https://billing.stripe.com:444/p":             false,
		"https://user@billing.stripe.com/p":            false,
		"https://checkout.stripe.com/c/pay/cs_1":       false,
		"https://billing.stripe.com.evil.example.test": false,
		"": false,
	} {
		if got := portalURLOK(raw); got != want {
			t.Errorf("portalURLOK(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestExpireRefusesBadID(t *testing.T) {
	newFakeHost(t)
	f := useStripe(t)
	for _, id := range []string{"", "cs/../x", "cs_1?x=1", "cs 1", strings.Repeat("a", 256)} {
		if err := stripeExpireSession(testStripeConfig(), id, deadline{}); !errors.Is(err, errProviderRefused) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("%d calls reached the host", len(f.calls))
	}
	f.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_1/expire"] = [2]string{"200", "{}"}
	if err := stripeExpireSession(testStripeConfig(), "cs_test_1", deadline{}); err != nil || len(f.calls) != 1 {
		t.Fatalf("good id: %v, %d calls", err, len(f.calls))
	}
}

func TestIdemKeyLength(t *testing.T) {
	short := idemKey("co", "12", attemptHash(url.Values{"a": {"1"}}))
	if len(short) > maxIdemKey || !strings.HasPrefix(short, "hm-class-co-12-") {
		t.Errorf("short key %q", short)
	}
	a, b := idemKey(strings.Repeat("x", 300), "1"), idemKey(strings.Repeat("x", 300), "2")
	if len(a) > maxIdemKey || len(b) > maxIdemKey || a == b {
		t.Errorf("long keys: %d %d equal=%v", len(a), len(b), a == b)
	}
	if attemptHash(url.Values{"a": {"1"}}) == attemptHash(url.Values{"a": {"2"}}) {
		t.Error("different forms, same hash")
	}
}
