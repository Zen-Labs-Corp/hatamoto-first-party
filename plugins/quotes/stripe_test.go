package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const testStripeKey = "sk_test_abcdefghij1234"

func stripeSig(secret, body string, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "." + body))
	return "t=" + ts + ",v1=" + hex.EncodeToString(m.Sum(nil))
}

func TestVerifyStripeSignature(t *testing.T) {
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	const secret, body = "whsec_abcdefghij1234", `{"id":"evt_1"}`
	good := stripeSig(secret, body, at)
	manyV1 := "t=" + strconv.FormatInt(at.Unix(), 10) + strings.Repeat(",v1=00", 9)
	for _, c := range []struct {
		name, secret, header, body string
		at                         time.Time
		want                       bool
	}{
		{"good", secret, good, body, at, true},
		{"within tolerance", secret, good, body, at.Add(299 * time.Second), true},
		{"wrong secret", "whsec_other_other_1", good, body, at, false},
		{"body changed", secret, good, body + " ", at, false},
		{"301 seconds old", secret, good, body, at.Add(301 * time.Second), false},
		{"from the future", secret, good, body, at.Add(-301 * time.Second), false},
		{"nine v1 entries", secret, manyV1, body, at, false},
		{"empty header", secret, "", body, at, false},
		{"empty secret", "", good, body, at, false},
		{"no v1", secret, "t=" + strconv.FormatInt(at.Unix(), 10), body, at, false},
	} {
		if got := verifyStripeSignature(c.secret, c.header, c.body, c.at); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func checkoutArgs() checkoutIn {
	return checkoutIn{QuoteID: 5, AcceptanceID: 12, Version: 1, Attempt: 0, Ref: "Q-1001", Email: "priya@example.com",
		Currency: "GBP", Amount: 171360, SuccessURL: "https://site.example/quote?s=paid&t=x", CancelURL: "https://site.example/quote?s=cancel&t=x",
		ExpiresAt: time.Date(2027, 1, 2, 11, 0, 0, 0, time.UTC)}
}

func TestStripeCreateSession(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) {
		return `{"status":200,"body":"{\"id\":\"cs_test_abc\",\"url\":\"https://checkout.stripe.com/c/pay/cs_test_abc\"}"}`, nil
	}
	id, pageURL, err := stripeCreateSession(testStripeKey, checkoutArgs(), deadline{})
	if err != nil || id != "cs_test_abc" || pageURL != "https://checkout.stripe.com/c/pay/cs_test_abc" {
		t.Fatalf("create = %q %q %v", id, pageURL, err)
	}
	a := h.fetches[0]
	headers, _ := a["headers"].(map[string]string)
	if a["url"] != "https://api.stripe.com/v1/checkout/sessions" || a["method"] != "POST" ||
		headers["Authorization"] != "Bearer "+testStripeKey || !regexp.MustCompile(`^quotes-12-0-[0-9a-f]{16}$`).MatchString(headers["Idempotency-Key"]) {
		t.Fatalf("call = %v", a)
	}
	form, err := url.ParseQuery(a["body"].(string))
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"mode": "payment", "line_items[0][price_data][unit_amount]": "171360", "line_items[0][price_data][currency]": "gbp",
		"line_items[0][price_data][product_data][name]": "Deposit for quote Q-1001", "client_reference_id": "quotes-12",
		"metadata[hm_plugin]": "quotes", "metadata[quote_id]": "5", "metadata[version]": "1", "metadata[acceptance_id]": "12",
		"expires_at": "1798887600", "customer_email": "priya@example.com",
	} {
		if form.Get(k) != want {
			t.Errorf("form %s = %q, want %q", k, form.Get(k), want)
		}
	}
	for _, amount := range []int64{0, -1, maxTotalCents + 1} {
		o := checkoutArgs()
		o.Amount = amount
		if _, _, err := stripeCreateSession(testStripeKey, o, deadline{}); err != errProviderRefused {
			t.Errorf("amount %d: err = %v", amount, err)
		}
	}
	if len(h.fetches) != 1 {
		t.Errorf("a refused amount reached the host: %d calls", len(h.fetches))
	}
}

func TestStripeCreateSessionErrors(t *testing.T) {
	for _, c := range []struct {
		name, cell string
		want       error
	}{
		{"server error", `{"status":500,"body":"secret detail sk_test_leak"}`, errProviderDown},
		{"rate limited", `{"status":429,"body":""}`, errProviderDown},
		{"refused", `{"status":400,"body":"{\"error\":\"card sk_test_leak\"}"}`, errProviderRefused},
		{"other host", `{"status":200,"body":"{\"id\":\"cs_test_abc\",\"url\":\"https://evil.example/pay\"}"}`, errProviderBadAnswer},
		{"http url", `{"status":200,"body":"{\"id\":\"cs_test_abc\",\"url\":\"http://checkout.stripe.com/x\"}"}`, errProviderBadAnswer},
		{"not a session id", `{"status":200,"body":"{\"id\":\"pi_test_abc\",\"url\":\"https://checkout.stripe.com/x\"}"}`, errProviderBadAnswer},
		{"not json", `{"status":200,"body":"nope"}`, errProviderBadAnswer},
		{"truncated", `{"status":200,"body":"{}","truncated":true}`, errProviderBadAnswer},
	} {
		h := newFakeHost(t)
		h.fetch = func(map[string]any) (string, error) { return c.cell, nil }
		_, _, err := stripeCreateSession(testStripeKey, checkoutArgs(), deadline{})
		if err != c.want {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "leak") {
			t.Errorf("%s: the error holds the answer: %v", c.name, err)
		}
	}
	h := newFakeHost(t)
	if _, _, err := stripeCreateSession(testStripeKey, checkoutArgs(), deadline{}); err != errProviderDown {
		t.Errorf("host failure: err = %v", err)
	}
	if _, _, err := stripeCreateSession("", checkoutArgs(), deadline{}); err != errProviderRefused {
		t.Errorf("no key: err = %v", err)
	}
	if len(h.fetches) != 1 {
		t.Errorf("calls = %d, want 1 (no key makes none)", len(h.fetches))
	}
}

func TestFetchJSONRefusesBeforeTheHost(t *testing.T) {
	h := newFakeHost(t)
	for _, u := range []string{"http://api.stripe.com/v1/x", "https://evil.example/v1/x", "https://user@api.stripe.com/v1/x", "https://api.stripe.com:444/v1/x"} {
		if _, _, err := fetchJSON("GET", u, nil, "", deadline{}); err != errProviderRefused {
			t.Errorf("%s: err = %v", u, err)
		}
	}
	if h.otherCalls(sdk.FnHTTPFetch) != 0 {
		t.Error("a refused URL reached the host")
	}
	if _, _, err := fetchJSON("GET", "https://api.stripe.com/v1/x", nil, "", newDeadline(time.Second)); err != errNoTime {
		t.Errorf("short deadline: err = %v", err)
	}
	if checkoutURLOK("https://checkout.stripe.com:8443/x") || !checkoutURLOK("https://checkout.stripe.com/c/pay/cs_test_1") {
		t.Error("checkoutURLOK is wrong")
	}
}

func TestStripeIdempotencyKeyIgnoresTheExpiry(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) {
		return `{"status":200,"body":"{\"id\":\"cs_test_abc\",\"url\":\"https://checkout.stripe.com/c/pay/cs_test_abc\"}"}`, nil
	}
	later := checkoutArgs()
	later.ExpiresAt = later.ExpiresAt.Add(time.Second)
	for _, o := range []checkoutIn{checkoutArgs(), checkoutArgs(), later} {
		if _, _, err := stripeCreateSession(testStripeKey, o, deadline{}); err != nil {
			t.Fatal(err)
		}
	}
	key := func(i int) string { return h.fetches[i]["headers"].(map[string]string)["Idempotency-Key"] }
	if key(0) != key(1) || key(0) != key(2) {
		t.Errorf("keys = %q %q %q", key(0), key(1), key(2))
	}
	other := checkoutArgs()
	other.Amount++
	if _, _, err := stripeCreateSession(testStripeKey, other, deadline{}); err != nil {
		t.Fatal(err)
	}
	if key(3) == key(0) {
		t.Error("a changed amount kept the key")
	}
}

// A site without dates sends the form it always did: no date metadata, and the
// idempotency key of the same parameters is the one the plugin made before
// dates existed.
func TestStripeCreateSessionDateMetadataOnlyWithAHold(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) {
		return `{"status":200,"body":"{\"id\":\"cs_test_abc\",\"url\":\"https://checkout.stripe.com/c/pay/cs_test_abc\"}"}`, nil
	}
	key := func(i int) string {
		headers, _ := h.fetches[i]["headers"].(map[string]string)
		return headers["Idempotency-Key"]
	}
	if _, _, err := stripeCreateSession(testStripeKey, checkoutArgs(), deadline{}); err != nil {
		t.Fatal(err)
	}
	if got := key(0); got != "quotes-12-0-d40b98af42b6eab5" {
		t.Errorf("trades idempotency key = %q, want the one from before dates", got)
	}
	if strings.Contains(h.fetches[0]["body"].(string), "date_id") {
		t.Error("date metadata without a hold")
	}
	o := checkoutArgs()
	o.DateID, o.HoldVersion = 9, 2
	if _, _, err := stripeCreateSession(testStripeKey, o, deadline{}); err != nil {
		t.Fatal(err)
	}
	form, _ := url.ParseQuery(h.fetches[1]["body"].(string))
	if form.Get("metadata[date_id]") != "9" || form.Get("metadata[hold_version]") != "2" {
		t.Errorf("metadata = %v", form)
	}
	if key(1) == key(0) {
		t.Error("a held-date session shares the idempotency key of a plain one")
	}
}
