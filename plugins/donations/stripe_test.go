package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const createURL = "POST https://api.stripe.com/v1/checkout/sessions"

func testSession() sessionIn {
	return sessionIn{GiftID: 42, AmountMinor: 2550, Currency: "GBP", ItemName: "Gift: Where most needed",
		Email: "donor@example.org", Origin: "https://example.org", CancelPath: "/donate?for=&amount=25&freq=one_off"}
}

func TestCreateSessionForm(t *testing.T) {
	newFakeHost(t)
	f := useStripe(t)
	f.answers[createURL] = [2]string{"200", `{"id":"cs_test_a1","url":"https://checkout.stripe.com/c/pay/cs_test_a1"}`}
	id, page, err := stripeCreateSession(withStripe(), testSession())
	if err != nil || id != "cs_test_a1" || page != "https://checkout.stripe.com/c/pay/cs_test_a1" {
		t.Fatalf("got %q %q %v", id, page, err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("%d calls", len(f.calls))
	}
	c := f.calls[0]
	form := c.form()
	want := map[string]string{
		"mode": "payment", "submit_type": "donate",
		"line_items[0][price_data][currency]":           "gbp",
		"line_items[0][price_data][unit_amount]":        "2550",
		"line_items[0][price_data][product_data][name]": "Gift: Where most needed",
		"line_items[0][quantity]":                       "1",
		"client_reference_id":                           "42",
		"metadata[gift_id]":                             "42",
		"customer_email":                                "donor@example.org",
		"cancel_url":                                    "https://example.org/donate?for=&amount=25&freq=one_off",
		"success_url":                                   "https://example.org/donate/thanks?session_id={CHECKOUT_SESSION_ID}",
	}
	for k, v := range want {
		if got := form.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if !strings.HasSuffix(form.Get("success_url"), "/donate/thanks?session_id={CHECKOUT_SESSION_ID}") {
		t.Error("success_url does not end with the session placeholder")
	}
	for _, k := range []string{"price", "price_id", "line_items[0][price]"} {
		if _, ok := form[k]; ok {
			t.Errorf("form has %s", k)
		}
	}
	if c.headers["Idempotency-Key"] != "donations-gift-42-create" {
		t.Errorf("Idempotency-Key = %q", c.headers["Idempotency-Key"])
	}
	if c.headers["Authorization"] != "Bearer "+testStripeKey || c.method != "POST" || c.url != "https://api.stripe.com/v1/checkout/sessions" {
		t.Errorf("call = %+v", c)
	}
}

func TestCreateSessionOmitsEmptyEmailAndCapsName(t *testing.T) {
	newFakeHost(t)
	f := useStripe(t)
	f.answers[createURL] = [2]string{"200", `{"id":"cs_test_a1","url":"https://checkout.stripe.com/c/pay/cs_test_a1"}`}
	in := testSession()
	in.Email = ""
	in.ItemName = strings.Repeat("é", 300)
	if _, _, err := stripeCreateSession(withStripe(), in); err != nil {
		t.Fatal(err)
	}
	form := f.calls[0].form()
	if _, ok := form["customer_email"]; ok {
		t.Error("customer_email sent for an empty address")
	}
	if n := len([]rune(form.Get("line_items[0][price_data][product_data][name]"))); n != 120 {
		t.Errorf("name has %d runes", n)
	}
}

func TestCreateSessionErrors(t *testing.T) {
	cases := []struct {
		name, status, body string
		want               error
	}{
		{"rate limited", "429", `{}`, errProviderDown},
		{"unavailable", "503", `{}`, errProviderDown},
		{"refused", "402", `{"error":{"message":"secret text"}}`, errProviderRefused},
		{"not json", "200", `nope`, errProviderBadAnswer},
		{"foreign url", "200", `{"id":"cs_test_a1","url":"https://evil.example/pay"}`, errProviderRefused},
		{"http url", "200", `{"id":"cs_test_a1","url":"http://checkout.stripe.com/pay"}`, errProviderRefused},
		{"url with user", "200", `{"id":"cs_test_a1","url":"https://checkout.stripe.com@evil.example/pay"}`, errProviderRefused},
		{"url with port", "200", `{"id":"cs_test_a1","url":"https://checkout.stripe.com:8443/pay"}`, errProviderRefused},
		{"bad id", "200", `{"id":"pi_test_a1","url":"https://checkout.stripe.com/pay"}`, errProviderRefused},
		{"id with slash", "200", `{"id":"cs_a/../b","url":"https://checkout.stripe.com/pay"}`, errProviderRefused},
	}
	for _, c := range cases {
		newFakeHost(t)
		f := useStripe(t)
		f.answers[createURL] = [2]string{c.status, c.body}
		_, _, err := stripeCreateSession(withStripe(), testSession())
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "secret text") {
			t.Errorf("%s: error carries the provider text", c.name)
		}
	}
	newFakeHost(t)
	f := useStripe(t)
	f.netErr = errors.New("net")
	if _, _, err := stripeCreateSession(withStripe(), testSession()); !errors.Is(err, errProviderDown) {
		t.Errorf("network error: %v", err)
	}
	if _, _, err := stripeCreateSession(defaultSettings(), testSession()); !errors.Is(err, errProviderRefused) {
		t.Errorf("no key: %v", err)
	}
}

func TestGetSession(t *testing.T) {
	newFakeHost(t)
	f := useStripe(t)
	f.answers["GET https://api.stripe.com/v1/checkout/sessions/cs_test_a1"] = [2]string{"200",
		`{"id":"cs_test_a1","payment_status":"paid","status":"complete","amount_total":2550,"currency":"gbp","payment_intent":"pi_1","client_reference_id":"42","metadata":{"gift_id":"42"}}`}
	got, err := stripeGetSession(withStripe(), "cs_test_a1")
	if err != nil || got.PaymentStatus != "paid" || got.AmountTotal != 2550 || got.Metadata["gift_id"] != "42" || got.ClientReference != "42" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := stripeGetSession(withStripe(), "cs_x/../y"); !errors.Is(err, errProviderRefused) {
		t.Errorf("bad id: %v", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("%d calls, a bad id must not reach the network", len(f.calls))
	}
}

func TestVerifyStripeSignature(t *testing.T) {
	const body = `{"id":"evt_1"}`
	at := time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)
	good := signedHook(body, at)
	v1 := good[strings.Index(good, "v1="):]
	ts := func(d time.Duration) string { return signedHook(body, at.Add(d)) }
	cases := []struct {
		name, secret, header, body string
		want                       bool
	}{
		{"valid", testStripeSecret, good, body, true},
		{"wrong secret", "whsec_otherother1", good, body, false},
		{"body changed", testStripeSecret, good, body + " ", false},
		{"empty secret", "", good, body, false},
		{"empty header", testStripeSecret, "", body, false},
		{"301 s old", testStripeSecret, ts(-301 * time.Second), body, false},
		{"301 s ahead", testStripeSecret, ts(301 * time.Second), body, false},
		{"299 s old", testStripeSecret, ts(-299 * time.Second), body, true},
		{"299 s ahead", testStripeSecret, ts(299 * time.Second), body, true},
		{"no v1", testStripeSecret, "t=" + strings.Split(strings.Split(good, ",")[0], "=")[1], body, false},
		{"no t", testStripeSecret, v1, body, false},
		{"two t", testStripeSecret, good + ",t=1", body, false},
		{"v0 only", testStripeSecret, "t=1,v0=ab", body, false},
		{"bad hex", testStripeSecret, strings.Split(good, ",")[0] + ",v1=zz", body, false},
		{"eight v1", testStripeSecret, good + strings.Repeat(","+v1, 7), body, true},
		{"nine v1", testStripeSecret, good + strings.Repeat(","+v1, 8), body, false},
		{"header too long", testStripeSecret, good + ",x=" + strings.Repeat("a", 1100), body, false},
		{"wrong scheme second", testStripeSecret, good + ",v1=" + strings.Repeat("0", 64), body, true},
	}
	for _, c := range cases {
		if got := verifyStripeSignature(c.secret, c.header, c.body, at); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCreateSessionRecurringForm(t *testing.T) {
	cases := []struct{ freq, interval string }{{"monthly", "month"}, {"yearly", "year"}, {"weekly", "week"}}
	for _, c := range cases {
		newFakeHost(t)
		f := useStripe(t)
		f.answers[createURL] = [2]string{"200", `{"id":"cs_test_a1","url":"https://checkout.stripe.com/c/pay/cs_test_a1"}`}
		in := testSession()
		in.Frequency = c.freq
		if _, _, err := stripeCreateSession(withStripe(), in); err != nil {
			t.Fatal(err)
		}
		form := f.calls[0].form()
		if form.Get("mode") != "subscription" || form.Get("line_items[0][price_data][recurring][interval]") != c.interval ||
			form.Get("subscription_data[metadata][gift_id]") != "42" || form.Get("metadata[gift_id]") != "42" ||
			form.Get("metadata[gift_tag]") != giftTag(testStripeSecret, 42) || form.Get("subscription_data[metadata][gift_tag]") != giftTag(testStripeSecret, 42) {
			t.Errorf("%s: form = %v", c.freq, form)
		}
		if _, ok := form["submit_type"]; ok {
			t.Errorf("%s: submit_type in subscription mode", c.freq)
		}
	}
}

func TestCreateSessionCustomerExcludesEmail(t *testing.T) {
	for cust, wantCustomer := range map[string]bool{"cus_abc123": true, "evil": false, "": false} {
		newFakeHost(t)
		f := useStripe(t)
		f.answers[createURL] = [2]string{"200", `{"id":"cs_test_a1","url":"https://checkout.stripe.com/c/pay/cs_test_a1"}`}
		in := testSession()
		in.Customer = cust
		if _, _, err := stripeCreateSession(withStripe(), in); err != nil {
			t.Fatal(err)
		}
		form := f.calls[0].form()
		if (form.Get("customer") != "") != wantCustomer || (form.Get("customer_email") != "") == wantCustomer {
			t.Errorf("customer %q: form = %v", cust, form)
		}
	}
}
