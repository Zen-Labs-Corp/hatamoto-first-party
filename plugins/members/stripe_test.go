package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func sign(secret, ts, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "." + body))
	return hex.EncodeToString(m.Sum(nil))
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
		{"spaces after commas", testStripeSecret, "t=" + ts + ", v1=" + good, body, at, true},
		{"edge of tolerance past", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(300 * time.Second), true},
		{"edge of tolerance future", testStripeSecret, "t=" + ts + ",v1=" + good, body, at.Add(-300 * time.Second), true},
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
		{"not hex", testStripeSecret, "t=" + ts + ",v1=zz", body, at, false},
		{"negative t", testStripeSecret, "t=-1,v1=" + good, body, at, false},
		{"too many v1", testStripeSecret, "t=" + ts + strings.Repeat(",v1="+other, 8) + ",v1=" + good, body, at, false},
	}
	for _, c := range cases {
		if got := verifyStripeSignature(c.secret, c.header, c.body, c.at); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestStripeCallErrorsHideKey(t *testing.T) {
	newFakeHost(t)
	f := useStripe(t)
	s := withStripe()
	f.answers["POST "+stripeAPI+"/v1/products"] = [2]string{"200", `{"id":"prod_1"}`}
	f.answers["GET "+stripeAPI+"/v1/refused"] = [2]string{"402", `{"error":"` + testStripeKey + `"}`}
	f.answers["GET "+stripeAPI+"/v1/down"] = [2]string{"503", `{"error":"` + testStripeKey + `"}`}
	f.answers["GET "+stripeAPI+"/v1/limited"] = [2]string{"429", ``}
	f.answers["GET "+stripeAPI+"/v1/garbled"] = [2]string{"200", `not json ` + testStripeKey}

	var out struct {
		ID string `json:"id"`
	}
	form := url.Values{"name": {"Pro"}}
	if err := stripeCall(s, "POST", "/v1/products", form, "hm-members-x", deadline{}, &out); err != nil || out.ID != "prod_1" {
		t.Fatalf("ok call: %v %+v", err, out)
	}
	c := f.calls[0]
	if c.headers["Authorization"] != "Bearer "+testStripeKey || c.headers["Idempotency-Key"] != "hm-members-x" ||
		c.headers["Content-Type"] != "application/x-www-form-urlencoded" || c.form().Get("name") != "Pro" {
		t.Fatalf("request %+v", c)
	}
	for path, want := range map[string]error{
		"/v1/refused": errProviderRefused, "/v1/down": errProviderDown, "/v1/limited": errProviderDown,
		"/v1/garbled": errProviderBadAnswer, "/v1/unknown": errProviderRefused,
	} {
		err := stripeCall(s, "GET", path, nil, "", deadline{}, &out)
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
		if err != nil && strings.Contains(err.Error(), testStripeKey) {
			t.Errorf("%s: error holds the key", path)
		}
	}
	f.netErr = errors.New("dial " + testStripeKey)
	if err := stripeCall(s, "GET", "/v1/x", nil, "", deadline{}, nil); !errors.Is(err, errProviderDown) || strings.Contains(err.Error(), testStripeKey) {
		t.Errorf("network error: %v", err)
	}
	f.netErr = nil
	n := len(f.calls)
	if err := stripeCall(settings{}, "GET", "/v1/x", nil, "", deadline{}, nil); !errors.Is(err, errProviderRefused) || len(f.calls) != n {
		t.Errorf("no key: %v, %d calls", err, len(f.calls)-n)
	}
	useClock(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	if err := stripeCall(s, "GET", "/v1/x", nil, "", newDeadline(time.Second), nil); !errors.Is(err, errNoTime) || len(f.calls) != n {
		t.Errorf("short deadline: %v", err)
	}
}

func TestStripeSettings(t *testing.T) {
	if (settings{}).stripeReady() || (settings{}).hookReady() || (settings{}).stripeMode() != "" {
		t.Error("empty settings are ready")
	}
	if s := (settings{StripeSecretKey: "sk_test_short"}); s.stripeReady() {
		t.Error("a malformed key is accepted")
	}
	s := withStripe()
	if !s.stripeReady() || !s.hookReady() || s.stripeMode() != "test" {
		t.Errorf("test settings: %v %v %q", s.stripeReady(), s.hookReady(), s.stripeMode())
	}
	if (settings{StripeSecretKey: "rk_live_fakekey0001"}).stripeMode() != "live" {
		t.Error("live key is not live")
	}
	for _, c := range []struct {
		in   *int
		want int
	}{{nil, 7}, {new(0), 0}, {new(12), 12}, {new(99), 30}, {new(-3), 0}} {
		if got := (settings{PastDueGraceDays: c.in}).graceDays(); got != c.want {
			t.Errorf("graceDays = %d, want %d", got, c.want)
		}
	}
}

func TestLeaveURLChecks(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://checkout.stripe.com/c/pay/cs_test_1#frag": true,
		"http://checkout.stripe.com/c/pay/x":               false,
		"https://user@checkout.stripe.com/x":               false,
		"https://checkout.stripe.com:8443/x":               false,
		"https://checkout.stripe.com.evil.example/x":       false,
		"https://billing.stripe.com/p/session/x":           false,
		"//checkout.stripe.com/x":                          false,
		"/relative":                                        false,
		"":                                                 false,
	} {
		if got := checkoutURLOK(raw); got != want {
			t.Errorf("checkoutURLOK(%q) = %v", raw, got)
		}
	}
	if !portalURLOK("https://billing.stripe.com/p/session/x") || portalURLOK("https://checkout.stripe.com/x") || portalURLOK("http://billing.stripe.com/x") {
		t.Error("portalURLOK")
	}
}

func TestLeavePageNoScript(t *testing.T) {
	r := leavePage("Continue", "You are going to Stripe & back.", "https://checkout.stripe.com/c/pay/x?a=1&b=2", "Continue to checkout")
	if r.Status != 200 || r.Headers["Cache-Control"] != "no-store, private" || !strings.HasPrefix(r.Headers["Content-Type"], "text/html") {
		t.Fatalf("response %d %v", r.Status, r.Headers)
	}
	for _, bad := range []string{"<script", "<form", "onclick", "javascript:"} {
		if strings.Contains(strings.ToLower(r.Body), bad) {
			t.Errorf("page holds %q", bad)
		}
	}
	if !strings.Contains(r.Body, `href="https://checkout.stripe.com/c/pay/x?a=1&amp;b=2"`) || !strings.Contains(r.Body, "Stripe &amp; back.") {
		t.Errorf("link or text not escaped as expected:\n%s", r.Body)
	}
	n := noticePage(503, "Payments are not set up", "Payments are not set up on this site yet.", "")
	if n.Status != 503 || strings.Contains(n.Body, "<a ") || !strings.Contains(n.Body, "not set up on this site yet") {
		t.Errorf("notice %d\n%s", n.Status, n.Body)
	}
}
