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

	"hatamoto.dev/sdk"
)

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
	h := newProviderHost(t)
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
		_, _, err := stripeCreateSession(testKeys(), sessionIn{Mode: "payment", Kind: "deposit", Booking: 7, Currency: "EUR", Amount: 100}, deadline{})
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

func TestSetupSessionForm(t *testing.T) {
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`}
	exp := now().Add(31 * time.Minute)
	id, u, err := stripeCreateSession(testKeys(), sessionIn{
		Mode: "setup", Kind: "guarantee", Booking: 7, Customer: "cus_1", Submit: "A 20.00 EUR fee.",
		Success: "https://example.org/ok", Cancel: "https://example.org/no", ExpiresAt: exp, Idem: "tb-guarantee-7-0",
	}, deadline{})
	if err != nil || id != "cs_test_1" || !checkoutURLOK(u) {
		t.Fatalf("%q %q %v", id, u, err)
	}
	f := h.calls[0]
	if f.headers["Idempotency-Key"] != "tb-guarantee-7-0" || f.headers["Authorization"] != "Bearer "+testStripeKey {
		t.Errorf("headers %v", f.headers)
	}
	got := formOf(t, f)
	want := map[string]string{
		"mode": "setup", "customer": "cus_1", "payment_method_types[0]": "card", "client_reference_id": "7",
		"metadata[tb_kind]": "guarantee", "metadata[tb_booking]": "7", "setup_intent_data[metadata][tb_booking]": "7",
		"metadata[tb_site]": testSite, "setup_intent_data[metadata][tb_site]": testSite,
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
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_2","url":"https://checkout.stripe.com/c/pay/cs_test_2"}`}
	_, _, err := stripeCreateSession(testKeys(), sessionIn{Mode: "payment", Kind: "deposit", Booking: 7, Amount: 3000, Currency: "EUR", Label: "Deposit, booking 7", ExpiresAt: now().Add(time.Hour)}, deadline{})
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

func TestEnquirySessionForm(t *testing.T) {
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_3","url":"https://checkout.stripe.com/c/pay/cs_test_3"}`}
	_, _, err := stripeCreateSession(testKeys(), sessionIn{Mode: "payment", Kind: "enquiry", Enquiry: 3, Amount: 20000, Currency: "EUR", Label: "Deposit: The Cellar", ExpiresAt: now().Add(time.Hour)}, deadline{})
	if err != nil {
		t.Fatal(err)
	}
	got := formOf(t, h.calls[0])
	want := map[string]string{
		"client_reference_id":                       "enquiry-3",
		"metadata[tb_kind]":                         "enquiry",
		"metadata[tb_enquiry]":                      "3",
		"payment_intent_data[metadata][tb_kind]":    "enquiry",
		"payment_intent_data[metadata][tb_enquiry]": "3",
		"line_items[0][price_data][unit_amount]":    "20000",
	}
	for k, v := range want {
		if got.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, got.Get(k), v)
		}
	}
	if got.Get("metadata[tb_site]") != testSite || got.Get("payment_intent_data[metadata][tb_site]") != testSite {
		t.Errorf("site keys: %v", got)
	}
	for k := range got {
		if strings.Contains(k, "tb_booking") || strings.Contains(k, "email") {
			t.Errorf("unexpected key %s", k)
		}
	}
}

func TestGiftSessionForm(t *testing.T) {
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_4","url":"https://checkout.stripe.com/c/pay/cs_test_4"}`}
	_, _, err := stripeCreateSession(testKeys(), sessionIn{Mode: "payment", Kind: "gift", Gift: 7, Amount: 5000, Currency: "EUR", Label: "Gift card", ExpiresAt: now().Add(time.Hour)}, deadline{})
	if err != nil {
		t.Fatal(err)
	}
	got := formOf(t, h.calls[0])
	want := map[string]string{
		"client_reference_id":                    "gift-7",
		"metadata[tb_kind]":                      "gift",
		"metadata[tb_gift]":                      "7",
		"payment_intent_data[metadata][tb_kind]": "gift",
		"payment_intent_data[metadata][tb_gift]": "7",
		"line_items[0][price_data][unit_amount]": "5000",
	}
	for k, v := range want {
		if got.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, got.Get(k), v)
		}
	}
	for k := range got {
		if strings.Contains(k, "tb_booking") || strings.Contains(k, "tb_enquiry") || strings.Contains(k, "email") || strings.Contains(k, "promotion") {
			t.Errorf("unexpected key %s", k)
		}
	}
}

func TestSessionInOKGift(t *testing.T) {
	good := sessionIn{Mode: "payment", Kind: "gift", Gift: 1}
	bad := map[string]sessionIn{
		"booking set":  {Mode: "payment", Kind: "gift", Gift: 1, Booking: 2},
		"enquiry set":  {Mode: "payment", Kind: "gift", Gift: 1, Enquiry: 2},
		"no gift id":   {Mode: "payment", Kind: "gift"},
		"setup":        {Mode: "setup", Kind: "gift", Gift: 1},
		"deposit+gift": {Mode: "payment", Kind: "deposit", Booking: 2, Gift: 1},
		"enquiry+gift": {Mode: "payment", Kind: "enquiry", Enquiry: 2, Gift: 1},
	}
	if !sessionInOK(good) {
		t.Error("a gift session is refused")
	}
	for name, in := range bad {
		if sessionInOK(in) {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestOffSession402Decoded(t *testing.T) {
	h := newProviderHost(t)
	const path = "POST https://api.stripe.com/v1/payment_intents"
	h.answers[path] = [2]string{"402", `{"error":{"code":"authentication_required","message":"` + testStripeKey + `","payment_intent":{"id":"pi_3abc"}}}`}
	pi, status, dec, err := stripeChargeOffSession(testKeys(), "cus_1", "pm_1", 2000, "EUR", 7, "tb-fee-7-0", deadline{})
	if !errors.Is(err, errProviderRefused) || dec.Code != "authentication_required" || dec.IntentID != "pi_3abc" || pi != "" || status != "" {
		t.Fatalf("%q %q %+v %v", pi, status, dec, err)
	}
	got := formOf(t, h.calls[0])
	if got.Get("off_session") != "true" || got.Get("confirm") != "true" || got.Get("amount") != "2000" || got.Get("currency") != "eur" || got.Get("metadata[tb_kind]") != "fee" {
		t.Errorf("form %v", got)
	}
	// A garbage body gives a fixed error and an empty decline.
	h.answers[path] = [2]string{"402", `<html>` + testStripeKey}
	_, _, dec, err = stripeChargeOffSession(testKeys(), "cus_1", "pm_1", 2000, "EUR", 7, "tb-fee-7-1", deadline{})
	if !errors.Is(err, errProviderRefused) || dec != (stripeDecline{}) || strings.Contains(err.Error(), "sk_") {
		t.Errorf("garbage: %+v %v", dec, err)
	}
	// A hostile intent id never gets through.
	h.answers[path] = [2]string{"402", `{"error":{"code":"card_declined","payment_intent":{"id":"pi_1/../x"}}}`}
	_, _, dec, _ = stripeChargeOffSession(testKeys(), "cus_1", "pm_1", 2000, "EUR", 7, "tb-fee-7-2", deadline{})
	if dec.Code != "card_declined" || dec.IntentID != "" {
		t.Errorf("hostile id: %+v", dec)
	}
	// 200 requires_action is returned as a status.
	h.answers[path] = [2]string{"200", `{"id":"pi_3def","status":"requires_action"}`}
	pi, status, _, err = stripeChargeOffSession(testKeys(), "cus_1", "pm_1", 2000, "EUR", 7, "tb-fee-7-3", deadline{})
	if err != nil || pi != "pi_3def" || status != "requires_action" {
		t.Errorf("%q %q %v", pi, status, err)
	}
}

func TestSetupIntentAndRefund(t *testing.T) {
	h := newProviderHost(t)
	h.answers["GET https://api.stripe.com/v1/setup_intents/seti_1"] = [2]string{"200", `{"status":"succeeded","customer":"cus_1","payment_method":"pm_1"}`}
	pm, cus, st, err := stripeGetSetupIntent(testKeys(), "seti_1", deadline{})
	if err != nil || pm != "pm_1" || cus != "cus_1" || st != "succeeded" {
		t.Fatalf("%q %q %q %v", pm, cus, st, err)
	}
	if _, _, _, err := stripeGetSetupIntent(testKeys(), "seti_1/../x", deadline{}); !errors.Is(err, errProviderRefused) {
		t.Errorf("bad id: %v", err)
	}
	h.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_1"}`}
	if id, err := stripeRefund(testKeys(), "pi_1", 500, "tb-refund-3-0", deadline{}); err != nil || id != "re_1" {
		t.Fatalf("%q %v", id, err)
	}
	if _, err := stripeRefund(testKeys(), "pi_1", 0, "k", deadline{}); !errors.Is(err, errProviderRefused) {
		t.Errorf("zero refund: %v", err)
	}
	h.answers["POST https://api.stripe.com/v1/customers"] = [2]string{"200", `{"id":"cus_9"}`}
	if id, err := stripeCreateCustomer(testKeys(), 7, "tb-customer-7-0", deadline{}); err != nil || id != "cus_9" {
		t.Fatalf("%q %v", id, err)
	}
	got := formOf(t, h.calls[len(h.calls)-1])
	if len(got) != 2 || got.Get("metadata[tb_booking]") != "7" || got.Get("metadata[tb_site]") != testSite {
		t.Errorf("customer form %v", got)
	}
}

func TestIdemKeyFormat(t *testing.T) {
	installCache = testSite
	t.Cleanup(func() { installCache = "" })
	if got, err := idemKey("deposit", 42, 0); err != nil || got != "tb-"+testSite+"-deposit-42-0" {
		t.Errorf("%q %v", got, err)
	}
	if got, err := idemKey("refund", 7, 3); err != nil || got != "tb-"+testSite+"-refund-7-3" {
		t.Errorf("%q %v", got, err)
	}
}

// The payment session takes cards only: a delayed-notification method would
// pay after the hold lapsed, and nothing would confirm or refund it.
func TestPaymentSessionCardOnly(t *testing.T) {
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`}
	_, _, err := stripeCreateSession(testKeys(), sessionIn{
		Mode: "payment", Kind: "deposit", Booking: 7, Amount: 2000, Currency: "EUR", Label: "Deposit",
		Success: "https://example.org/ok", Cancel: "https://example.org/no", ExpiresAt: now().Add(31 * time.Minute), Idem: "tb-deposit-7-0",
	}, deadline{})
	if err != nil {
		t.Fatal(err)
	}
	if got := formOf(t, h.calls[0]).Get("payment_method_types[0]"); got != "card" {
		t.Errorf("payment_method_types[0] = %q", got)
	}
}

func TestPaymentSessionPromoOnlyWhenSet(t *testing.T) {
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`}
	exp := now().Add(31 * time.Minute)
	for _, c := range []struct {
		name string
		in   sessionIn
		want bool
	}{
		{"deposit off", sessionIn{Mode: "payment", Kind: "deposit"}, false},
		{"deposit on", sessionIn{Mode: "payment", Kind: "deposit", Promo: true}, true},
		{"prepaid on", sessionIn{Mode: "payment", Kind: "prepaid", Promo: true}, true},
		{"fee link never", sessionIn{Mode: "payment", Kind: "fee", Customer: "cus_1", Promo: true}, false},
		{"setup never", sessionIn{Mode: "setup", Kind: "guarantee", Customer: "cus_1", Promo: true}, false},
		{"enquiry never", sessionIn{Mode: "payment", Kind: "enquiry", Enquiry: 3, Promo: true}, false},
	} {
		c.in.Booking, c.in.Amount, c.in.Currency, c.in.ExpiresAt = 7, 2000, "EUR", exp
		if c.in.Kind == "enquiry" {
			c.in.Booking = 0
		}
		h.calls = nil
		if _, _, err := stripeCreateSession(testKeys(), c.in, deadline{}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := formOf(t, h.calls[0])
		if (got.Get("allow_promotion_codes") == "true") != c.want {
			t.Errorf("%s: allow_promotion_codes = %q, want %v", c.name, got.Get("allow_promotion_codes"), c.want)
		}
	}
}

// A fee link rides the saved customer and marks its intent fee_link; a setup
// session without a customer, or a kind that does not fit the mode, is refused
// before any call.
func TestSessionKindsAreChecked(t *testing.T) {
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`}
	if _, _, err := stripeCreateSession(testKeys(), sessionIn{Mode: "payment", Kind: "fee", Booking: 7, Amount: 2000, Currency: "EUR", Customer: "cus_1", ExpiresAt: now().Add(time.Hour)}, deadline{}); err != nil {
		t.Fatal(err)
	}
	got := formOf(t, h.calls[0])
	if got.Get("payment_intent_data[metadata][tb_kind]") != "fee_link" || got.Get("metadata[tb_kind]") != "fee" || got.Get("customer") != "cus_1" {
		t.Errorf("fee link form %v", got)
	}
	h.calls = nil
	for _, in := range []sessionIn{
		{Mode: "setup", Kind: "guarantee", Booking: 7},
		{Mode: "setup", Kind: "deposit", Booking: 7, Customer: "cus_1"},
		{Mode: "payment", Kind: "guarantee", Booking: 7},
		{Mode: "payment", Kind: "deposit"},
		{Mode: "subscription", Kind: "deposit", Booking: 7},
		{Mode: "payment", Kind: "enquiry"},
		{Mode: "setup", Kind: "enquiry", Enquiry: 3},
		{Mode: "payment", Kind: "enquiry", Enquiry: 3, Booking: 7},
		{Mode: "payment", Kind: "deposit", Booking: 7, Enquiry: 3},
	} {
		if _, _, err := stripeCreateSession(testKeys(), in, deadline{}); !errors.Is(err, errProviderRefused) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d calls for refused sessions", len(h.calls))
	}
}

// The Stripe fake serves the unit-test host: keys from settings, one request
// counted, the same idempotency key answered the same.
func TestFakeStripeOnFakeHost(t *testing.T) {
	h := newFakeHost(t)
	f := withFakeStripeHost(t, h)
	k := loadStripeKeys()
	if !k.ready() {
		t.Fatal("fake keys are not ready")
	}
	a, err := stripeCreateCustomer(k, 7, "tb-customer-7-0", deadline{})
	b, err2 := stripeCreateCustomer(k, 7, "tb-customer-7-0", deadline{})
	if err != nil || err2 != nil || a != b || f.fetches() != 2 {
		t.Fatalf("%q %q %v %v, %d fetches", a, b, err, err2, f.fetches())
	}
	if reqs := f.calls("POST /v1/customers"); len(reqs) != 2 || reqs[0].Form.Get("metadata[tb_booking]") != "7" {
		t.Errorf("recorded %+v", reqs)
	}
}
