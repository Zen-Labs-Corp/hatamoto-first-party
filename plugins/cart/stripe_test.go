package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// Placeholder keys: obviously fake, shaped to pass the setting patterns.
const (
	testStripeKey = "sk_test_fakekey0001"
	testHookKey   = "whsec_fakehook0001"
	testToken     = "0123456789abcdef0123456789abcdef"
)

func testFlow() flow {
	return flow{StripeKey: testStripeKey, HookSecret: testHookKey, InclTax: true}
}

// sessionOrder is a stored order of two lines, the second with a variant and a
// tax code.
func sessionOrder(method string) orderView {
	o := orderView{
		ID: 42, Token: testToken, Method: method, Currency: "GBP", Country: "GB", Attempt: 1,
		HoldUntil: time.Date(2027, 1, 1, 12, 31, 0, 0, time.UTC),
		Lines: []orderLine{
			{Pos: 1, ProductID: "p1", VariantKey: "", Name: "Tea tin", Unit: 1200, Qty: 2},
			{Pos: 2, ProductID: "p2", VariantKey: "red", Name: "Mug", VariantLabel: "Red", Unit: 850, Qty: 1, TaxCode: "txcd_99999999"},
		},
	}
	if method == "delivery" {
		o.RateKey, o.RateName, o.ShippingTotal = "std", "Standard", 495
	}
	return o
}

var stdRate = cartmath.Rate{Key: "std", Name: "Standard", Amount: 495, DaysMin: 2, DaysMax: 4}

// formGolden compares the decoded, sorted key=value lines of a form with a file.
func formGolden(t *testing.T, name string, form url.Values) {
	t.Helper()
	var lines []string
	for k, vs := range form {
		for _, v := range vs {
			lines = append(lines, k+"="+v)
		}
	}
	sort.Strings(lines)
	got := strings.Join(lines, "\n") + "\n"
	path := filepath.Join("testdata", name+".txt")
	if os.Getenv("CART_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("%s differs (CART_UPDATE_GOLDEN=1 rewrites it)\n--- got\n%s\n--- want\n%s", path, got, want)
	}
}

var cardKey = regexp.MustCompile(`(?i)card|cvc|number`)

// checkSessionKeys: nothing about a card is ever asked for, and no secret or
// total supplied by a form is in it.
func checkSessionKeys(t *testing.T, form url.Values) {
	t.Helper()
	for k, vs := range form {
		if cardKey.MatchString(k) && k != "client_reference_id" && !strings.HasPrefix(k, "phone_number_collection[") {
			t.Errorf("key %q looks like card data", k)
		}
		for _, v := range vs {
			if strings.Contains(v, testStripeKey) || strings.Contains(v, testHookKey) {
				t.Errorf("key %q carries a secret", k)
			}
		}
	}
}

func TestSessionFormDeliveryGolden(t *testing.T) {
	f := testFlow()
	f.AutoTax, f.Promo, f.Invoice, f.Phone = true, true, true, true
	form := sessionForm(sessionOrder("delivery"), f, "https://shop.example", stdRate, "", f.Promo, "")
	checkSessionKeys(t, form)
	formGolden(t, "stripe_session_delivery", form)
}

func TestSessionFormPickupGolden(t *testing.T) {
	form := sessionForm(sessionOrder("collection"), testFlow(), "https://shop.example", cartmath.Rate{}, "", false, "")
	checkSessionKeys(t, form)
	for k := range form {
		if strings.Contains(k, "shipping") || strings.Contains(k, "automatic_tax") || strings.Contains(k, "phone") || strings.Contains(k, "invoice") || strings.Contains(k, "promotion") {
			t.Errorf("pickup form has %q", k)
		}
	}
	formGolden(t, "stripe_session_pickup", form)
}

func TestSessionFormTaxBehaviour(t *testing.T) {
	f := testFlow()
	f.AutoTax, f.InclTax = true, false
	form := sessionForm(sessionOrder("delivery"), f, "https://shop.example", stdRate, "", f.Promo, "")
	if form.Get("line_items[0][price_data][tax_behavior]") != "exclusive" ||
		form.Get("shipping_options[0][shipping_rate_data][tax_behavior]") != "exclusive" {
		t.Errorf("exclusive prices: %v", form)
	}
}

func TestStripeCreateSessionCall(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) {
		return `{"status":200,"body":"{\"id\":\"cs_test_1\",\"url\":\"https://checkout.stripe.com/c/pay/cs_test_1\"}"}`, nil
	}
	form := sessionForm(sessionOrder("delivery"), testFlow(), "https://shop.example", stdRate, "", false, "")
	id, page, err := stripeCreateSession(testFlow(), form, sessionKey(testToken, 1), deadline{})
	if err != nil || id != "cs_test_1" || page != "https://checkout.stripe.com/c/pay/cs_test_1" {
		t.Fatalf("%q %q %v", id, page, err)
	}
	if len(h.fetches) != 1 {
		t.Fatalf("%d fetches", len(h.fetches))
	}
	c := h.fetches[0]
	hd := c["headers"].(map[string]string)
	if c["method"] != "POST" || c["url"] != "https://api.stripe.com/v1/checkout/sessions" ||
		hd["Idempotency-Key"] != "cart-"+testToken+"-1" || hd["Authorization"] != "Bearer "+testStripeKey ||
		hd["Content-Type"] != "application/x-www-form-urlencoded" {
		t.Errorf("call = %v", c)
	}
	if c["body"] != form.Encode() {
		t.Error("the body is not the form")
	}
	// The attempt number is in the key: a new session never reuses one.
	if sessionKey(testToken, 2) == sessionKey(testToken, 1) || sessionKey(strings.Repeat("b", 32), 1) == sessionKey(testToken, 1) {
		t.Error("session keys collide")
	}
}

func TestStripeSessionAnswerChecks(t *testing.T) {
	for name, body := range map[string]string{
		"no url":     `{"id":"cs_test_1"}`,
		"bad id":     `{"id":"cs/../x","url":"https://checkout.stripe.com/x"}`,
		"not json":   `nope`,
		"empty body": ``,
	} {
		h := newFakeHost(t)
		h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":` + jsonText(body) + `}`, nil }
		if _, _, err := stripeCreateSession(testFlow(), url.Values{}, "k", deadline{}); !errors.Is(err, errProviderBadAnswer) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func jsonText(s string) string {
	return strconv.Quote(s)
}

func TestStripeExpireSession(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":"{}"}`, nil }
	if err := stripeExpireSessionBy(testFlow(), "cs_test_1", deadline{}); err != nil {
		t.Fatal(err)
	}
	if h.fetches[0]["url"] != "https://api.stripe.com/v1/checkout/sessions/cs_test_1/expire" {
		t.Errorf("url = %v", h.fetches[0]["url"])
	}
	n := len(h.fetches)
	for _, id := range []string{"", "cs/../../v1/charges", "cs?x=1", "cs 1", strings.Repeat("a", 256)} {
		if err := stripeExpireSessionBy(testFlow(), id, deadline{}); !errors.Is(err, errProviderRefused) {
			t.Errorf("expire %q: %v", id, err)
		}
	}
	if err := stripeExpireSessionBy(flow{}, "cs_test_1", deadline{}); !errors.Is(err, errProviderRefused) {
		t.Errorf("no key: %v", err)
	}
	if len(h.fetches) != n {
		t.Errorf("%d calls reached the host", len(h.fetches)-n)
	}
}

// Whatever Stripe or the host says, the error is a fixed string with neither
// the key nor anything Stripe sent.
func TestStripeErrorsAreFixedStrings(t *testing.T) {
	cases := map[string]func(map[string]any) (string, error){
		"500":       func(map[string]any) (string, error) { return `{"status":500,"body":"` + testStripeKey + `"}`, nil },
		"429":       func(map[string]any) (string, error) { return `{"status":429,"body":"x"}`, nil },
		"401":       func(map[string]any) (string, error) { return `{"status":401,"body":"` + testStripeKey + `"}`, nil },
		"host":      func(map[string]any) (string, error) { return "", &sdk.HostError{Code: "boom", Message: testStripeKey} },
		"truncated": func(map[string]any) (string, error) { return `{"status":200,"body":"{","truncated":true}`, nil },
	}
	for name, fn := range cases {
		h := newFakeHost(t)
		h.fetch = fn
		_, _, err := stripeCreateSession(testFlow(), url.Values{}, "k", deadline{})
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if strings.Contains(err.Error(), testStripeKey) || strings.Contains(err.Error(), "boom") {
			t.Errorf("%s: error leaks: %v", name, err)
		}
	}
}

func TestStripeFetchRefusesOtherHosts(t *testing.T) {
	h := newFakeHost(t)
	for _, u := range []string{"http://api.stripe.com/x", "https://evil.example/x", "https://u@api.stripe.com/x", "https://api.stripe.com:444/x"} {
		if _, _, err := fetchJSON("GET", u, nil, "", deadline{}); !errors.Is(err, errProviderRefused) {
			t.Errorf("%s: %v", u, err)
		}
	}
	if len(h.fetches) != 0 {
		t.Error("a refused URL reached the host")
	}
	if _, _, err := fetchJSON("GET", stripeAPI+"/x", nil, "", newDeadline(time.Second)); !errors.Is(err, errNoTime) {
		t.Errorf("deadline: %v", err)
	}
}

func TestCheckoutURLOK(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://checkout.stripe.com/c/pay/cs_test_1":    true,
		"http://checkout.stripe.com/c/pay/cs_test_1":     false,
		"https://checkout.stripe.com:8443/c/pay":         false,
		"https://user@checkout.stripe.com/c/pay":         false,
		"https://checkout.stripe.com.evil.example/c/pay": false,
		"https://evil.example/checkout.stripe.com":       false,
		"https://api.stripe.com/v1/checkout/sessions":    false,
		"javascript:alert(1)":                            false,
		"mailto:checkout.stripe.com":                     false,
		"":                                               false,
		"//checkout.stripe.com/c/pay":                    false,
	} {
		if got := checkoutURLOK(raw); got != want {
			t.Errorf("%q = %v, want %v", raw, got, want)
		}
	}
}

func TestSiteOrigin(t *testing.T) {
	for url, want := range map[string]string{
		"https://shop.example/checkout":  "https://shop.example",
		"http://localhost:8080/checkout": "http://localhost:8080",
		"":                               "", "/checkout": "", "ftp://x/y": "",
	} {
		h := newFakeHost(t)
		h.entities = func(a map[string]any) (string, error) {
			if a["path"] != "/checkout" {
				t.Errorf("path = %v", a["path"])
			}
			return `{"url":` + jsonText(url) + `}`, nil
		}
		if got := siteOrigin(); got != want {
			t.Errorf("%q: %q, want %q", url, got, want)
		}
	}
	h := newFakeHost(t) // entities unavailable
	_ = h
	if siteOrigin() != "" {
		t.Error("a host failure gave an origin")
	}
}

func sign(secret, ts, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "." + body))
	return hex.EncodeToString(m.Sum(nil))
}

func TestVerifyStripeSignature(t *testing.T) {
	at := time.Unix(1800000000, 0)
	ts := strconv.FormatInt(at.Unix(), 10)
	body := `{"id":"evt_1", "type":"checkout.session.completed"}` // whitespace matters: the raw body is signed
	good := sign(testHookKey, ts, body)
	other := sign("whsec_otherfake01", ts, body)
	cases := []struct {
		name, secret, header, body string
		at                         time.Time
		want                       bool
	}{
		{"valid", testHookKey, "t=" + ts + ",v1=" + good, body, at, true},
		{"one of several v1", testHookKey, "t=" + ts + ",v1=" + other + ",v1=" + good + ",v0=ab", body, at, true},
		{"edge of tolerance past", testHookKey, "t=" + ts + ",v1=" + good, body, at.Add(300 * time.Second), true},
		{"stale", testHookKey, "t=" + ts + ",v1=" + good, body, at.Add(301 * time.Second), false},
		{"too far ahead", testHookKey, "t=" + ts + ",v1=" + good, body, at.Add(-301 * time.Second), false},
		{"wrong secret", "whsec_otherfake01", "t=" + ts + ",v1=" + good, body, at, false},
		{"body changed", testHookKey, "t=" + ts + ",v1=" + good, strings.ReplaceAll(body, " ", ""), at, false},
		{"empty secret", "", "t=" + ts + ",v1=" + sign("", ts, body), body, at, false},
		{"empty header", testHookKey, "", body, at, false},
		{"missing v1", testHookKey, "t=" + ts, body, at, false},
		{"missing t", testHookKey, "v1=" + good, body, at, false},
		{"duplicate t", testHookKey, "t=" + ts + ",t=" + ts + ",v1=" + good, body, at, false},
		{"negative t", testHookKey, "t=-5,v1=" + good, body, at, false},
		{"v1 not hex", testHookKey, "t=" + ts + ",v1=zz" + good[2:], body, at, false},
		{"nine v1", testHookKey, "t=" + ts + strings.Repeat(",v1="+other, 8) + ",v1=" + good, body, at, false},
		{"header too long", testHookKey, "t=" + ts + ",v1=" + good + ",x=" + strings.Repeat("a", 1024), body, at, false},
		{"garbage", testHookKey, "not a signature", body, at, false},
	}
	for _, c := range cases {
		if got := verifyStripeSignature(c.secret, c.header, c.body, c.at); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestStripeRefundCall(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":"{\"id\":\"re_test_1\"}"}`, nil }
	key := refundKey(testToken, 500)
	id, err := stripeRefund(testFlow(), "pi_test_1", 1250, key, deadline{})
	if err != nil || id != "re_test_1" {
		t.Fatalf("%q %v", id, err)
	}
	c := h.fetches[0]
	hd := c["headers"].(map[string]string)
	if c["method"] != "POST" || c["url"] != "https://api.stripe.com/v1/refunds" || hd["Idempotency-Key"] != "cart-refund-"+testToken+"-500" ||
		hd["Authorization"] != "Bearer "+testStripeKey {
		t.Errorf("call = %v", c)
	}
	if got, _ := url.ParseQuery(c["body"].(string)); got.Get("payment_intent") != "pi_test_1" || got.Get("amount") != "1250" || len(got) != 2 {
		t.Errorf("body = %v", c["body"])
	}
	// The key follows the refund sequence and the token.
	if refundKey(testToken, 0) == refundKey(testToken, 500) || refundKey(strings.Repeat("b", 32), 500) == key {
		t.Error("refund keys collide")
	}
}

func TestStripeRefundErrors(t *testing.T) {
	for name, c := range map[string]struct {
		cell string
		want error
	}{
		"500":      {`{"status":500,"body":"x"}`, errProviderDown},
		"429":      {`{"status":429,"body":"x"}`, errProviderDown},
		"400":      {`{"status":400,"body":"` + testStripeKey + `"}`, errProviderRefused},
		"bad id":   {`{"status":200,"body":"{\"id\":\"re/../x\"}"}`, errProviderBadAnswer},
		"no id":    {`{"status":200,"body":"{}"}`, errProviderBadAnswer},
		"not json": {`{"status":200,"body":"nope"}`, errProviderBadAnswer},
	} {
		h := newFakeHost(t)
		h.fetch = func(map[string]any) (string, error) { return c.cell, nil }
		if _, err := stripeRefund(testFlow(), "pi_test_1", 100, "k", deadline{}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		} else if strings.Contains(err.Error(), testStripeKey) {
			t.Errorf("%s: error leaks the key", name)
		}
	}
}

func TestStripeRefundRefusesBadInputWithoutAFetch(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct {
		pi     string
		amount int64
	}{{"", 100}, {"pi/../x", 100}, {"pi test", 100}, {"pi_test_1", 0}, {"pi_test_1", -5}, {"pi_test_1", maxRefundAmount + 1}} {
		if _, err := stripeRefund(testFlow(), c.pi, c.amount, "k", deadline{}); !errors.Is(err, errProviderRefused) {
			t.Errorf("%q %d: %v", c.pi, c.amount, err)
		}
	}
	if _, err := stripeRefund(flow{}, "pi_test_1", 100, "k", deadline{}); !errors.Is(err, errProviderRefused) {
		t.Errorf("no key: %v", err)
	}
	if len(h.fetches) != 0 {
		t.Errorf("%d calls reached the host", len(h.fetches))
	}
}

// exclusiveOrder is a delivery order whose total holds the table-mode tax on top.
func exclusiveOrder() orderView {
	o := sessionOrder("delivery")
	o.ItemsTotal, o.Total, o.TaxIncluded = 3250, 3250+495+749, 749
	return o
}

func TestSessionFormExclusiveTaxLine(t *testing.T) {
	f := testFlow()
	f.InclTax, f.TaxMode = false, taxTable
	form := sessionForm(exclusiveOrder(), f, "https://shop.example", stdRate, "", f.Promo, "")
	checkSessionKeys(t, form)
	for k, want := range map[string]string{
		"line_items[2][quantity]":                               "1",
		"line_items[2][price_data][unit_amount]":                "749",
		"line_items[2][price_data][currency]":                   "gbp",
		"line_items[2][price_data][product_data][name]":         "Tax",
		"line_items[2][price_data][tax_behavior]":               "exclusive",
		"line_items[0][price_data][tax_behavior]":               "exclusive",
		"line_items[1][price_data][tax_behavior]":               "exclusive",
		"shipping_options[0][shipping_rate_data][tax_behavior]": "exclusive",
	} {
		if got := form.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if form.Has("line_items[3][quantity]") || form.Has("automatic_tax[enabled]") {
		t.Errorf("table mode form: %v", form)
	}
}

func TestSessionFormInclusiveTableKeepsUnits(t *testing.T) {
	f := testFlow()
	f.TaxMode = taxTable
	o := sessionOrder("delivery")
	o.ItemsTotal, o.Total, o.TaxIncluded = 3250, 3250+495, 457
	form := sessionForm(o, f, "https://shop.example", stdRate, "", f.Promo, "")
	if form.Has("line_items[2][quantity]") {
		t.Error("an inclusive order got a Tax line")
	}
	if form.Get("line_items[0][price_data][unit_amount]") != "1200" || form.Get("line_items[0][price_data][tax_behavior]") != "inclusive" ||
		form.Get("shipping_options[0][shipping_rate_data][tax_behavior]") != "inclusive" {
		t.Errorf("inclusive form: %v", form)
	}
}

func TestSessionFormTaxModes(t *testing.T) {
	for _, c := range []struct {
		name     string
		mode     string
		autoTax  bool
		wantAuto bool
	}{
		{"flat", taxFlat, false, false}, {"table", taxTable, false, false}, {"stripe mode", taxStripe, false, true},
		{"0.1 switch", taxFlat, true, true},
	} {
		f := testFlow()
		f.TaxMode, f.AutoTax = c.mode, c.autoTax
		form := sessionForm(sessionOrder("delivery"), f, "https://shop.example", stdRate, "", f.Promo, "")
		if got := form.Get("automatic_tax[enabled]") == "true"; got != c.wantAuto {
			t.Errorf("%s: automatic_tax = %v", c.name, got)
		}
		if form.Get("line_items[0][price_data][tax_behavior]") == "" {
			t.Errorf("%s: a line has no tax_behavior", c.name)
		}
	}
}

func TestSessionFormTaxIDCollection(t *testing.T) {
	f := testFlow()
	if sessionForm(sessionOrder("delivery"), f, "https://shop.example", stdRate, "", f.Promo, "").Has("tax_id_collection[enabled]") {
		t.Error("tax ids collected without the setting")
	}
	f.TaxIDs = true
	form := sessionForm(sessionOrder("collection"), f, "https://shop.example", cartmath.Rate{}, "", f.Promo, "")
	checkSessionKeys(t, form)
	if form.Get("tax_id_collection[enabled]") != "true" {
		t.Errorf("form: %v", form)
	}
}

// discountedOrder is sessionOrder with 10% off the items (325, shared 240 and
// 85 over the lines) and the buyer's email.
func discountedOrder(method string) orderView {
	o := sessionOrder(method)
	id := int64(3)
	o.ItemsTotal, o.DiscountID, o.DiscountCode, o.DiscountTotal, o.CheckoutEmail = 3250, &id, "SPRING10", 325, "buyer@example.com"
	o.Lines[0].Discount, o.Lines[1].Discount = 240, 85
	o.Total = 3250 - 325 + o.ShippingTotal
	return o
}

func TestSessionFormDiscountGolden(t *testing.T) {
	f := testFlow()
	f.Promo = true
	coupon := couponID(testToken, 1)
	form := sessionForm(discountedOrder("delivery"), f, "https://shop.example", stdRate, coupon, false, "")
	checkSessionKeys(t, form)
	if form.Get("discounts[0][coupon]") != "cart-"+testToken+"-1" || form.Get("customer_email") != "buyer@example.com" || form.Has("allow_promotion_codes") {
		t.Errorf("form = %v", form)
	}
	formGolden(t, "stripe_session_discount", form)
	// Even asked for, the promotion box never rides along with a coupon.
	if sessionForm(discountedOrder("delivery"), f, "https://shop.example", stdRate, coupon, true, "").Has("allow_promotion_codes") {
		t.Error("coupon and promotion box together")
	}
}

func TestSessionFormFreeShippingAndPromo(t *testing.T) {
	o := sessionOrder("delivery")
	o.ShippingTotal, o.CheckoutEmail = 0, "buyer@example.com"
	f := testFlow()
	f.Promo = true
	form := sessionForm(o, f, "https://shop.example", stdRate, "", false, "")
	if form.Get("shipping_options[0][shipping_rate_data][fixed_amount][amount]") != "0" || form.Has("discounts[0][coupon]") || form.Has("allow_promotion_codes") {
		t.Errorf("free shipping form = %v", form)
	}
	// Without a live code or offer the 0.1 switch still works.
	if !sessionForm(o, f, "https://shop.example", stdRate, "", true, "").Has("allow_promotion_codes") {
		t.Error("the promotion box is gone without any discount")
	}
}

// What Stripe adds up from the form (lines, the tax line, minus the coupon,
// plus shipping) is the order's total in each tax mode.
func TestSessionFormAddsUpToTheOrderTotal(t *testing.T) {
	for name, c := range map[string]struct {
		mode string
		incl bool
		tax  int64
	}{"flat": {taxFlat, true, 0}, "table exclusive": {taxTable, false, 640}, "stripe": {taxStripe, true, 0}} {
		f := testFlow()
		f.TaxMode, f.InclTax = c.mode, c.incl
		o := discountedOrder("delivery")
		if c.tax > 0 {
			o.TaxIncluded = c.tax
			o.Total += c.tax
		}
		form := sessionForm(o, f, "https://shop.example", stdRate, couponID(testToken, 1), false, "")
		var sum int64
		for i := 0; form.Has("line_items[" + strconv.Itoa(i) + "][quantity]"); i++ {
			p := "line_items[" + strconv.Itoa(i) + "]"
			q, _ := strconv.ParseInt(form.Get(p+"[quantity]"), 10, 64)
			u, _ := strconv.ParseInt(form.Get(p+"[price_data][unit_amount]"), 10, 64)
			sum += q * u
		}
		ship, _ := strconv.ParseInt(form.Get("shipping_options[0][shipping_rate_data][fixed_amount][amount]"), 10, 64)
		if got := sum - o.DiscountTotal + ship; got != o.Total {
			t.Errorf("%s: form adds up to %d, order total %d", name, got, o.Total)
		}
	}
}

func TestStripeCreateCouponCall(t *testing.T) {
	h := newFakeHost(t)
	h.fetch = func(map[string]any) (string, error) {
		return `{"status":200,"body":"{\"id\":\"cart-` + testToken + `-1\"}"}`, nil
	}
	o := discountedOrder("delivery")
	id, err := stripeCreateCoupon(testFlow(), &o, 1, deadline{})
	if err != nil || id != "cart-"+testToken+"-1" {
		t.Fatalf("%q %v", id, err)
	}
	c := h.fetches[0]
	hd := c["headers"].(map[string]string)
	if c["method"] != "POST" || c["url"] != "https://api.stripe.com/v1/coupons" || hd["Idempotency-Key"] != "cart-coupon-"+testToken+"-1" || hd["Authorization"] != "Bearer "+testStripeKey {
		t.Errorf("call = %v", c)
	}
	body, _ := url.ParseQuery(c["body"].(string))
	for k, want := range map[string]string{"id": "cart-" + testToken + "-1", "amount_off": "325", "currency": "gbp", "duration": "once", "max_redemptions": "1", "name": "SPRING10"} {
		if body.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, body.Get(k), want)
		}
	}
	// An answer with another id is refused.
	h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":"{\"id\":\"other\"}"}`, nil }
	if _, err := stripeCreateCoupon(testFlow(), &o, 1, deadline{}); !errors.Is(err, errProviderBadAnswer) {
		t.Errorf("foreign id: %v", err)
	}
}

func TestSessionFormDigitalGolden(t *testing.T) {
	o := sessionOrder("digital")
	o.CheckoutEmail = "buyer@example.com"
	form := sessionForm(o, testFlow(), "https://shop.example", cartmath.Rate{}, "", false, "")
	checkSessionKeys(t, form)
	for k := range form {
		if strings.Contains(k, "shipping_address_collection") || strings.Contains(k, "shipping_options") {
			t.Errorf("digital form has %q", k)
		}
	}
	formGolden(t, "stripe_session_digital", form)
}

func giftcardOrder(method string, card int64) orderView {
	o := sessionOrder(method)
	o.CheckoutEmail = "buyer@example.com"
	o.GiftcardTotal = card
	return o
}

func TestSessionFormGiftCardGolden(t *testing.T) {
	o := giftcardOrder("digital", 1000)
	form := sessionForm(o, testFlow(), "https://shop.example", cartmath.Rate{}, couponID(testToken, 1), false, "")
	checkSessionKeys(t, form)
	formGolden(t, "stripe_session_giftcard", form)
}

func TestSessionFormGiftCardDeliveryIsALine(t *testing.T) {
	o := giftcardOrder("delivery", 3295)
	o.Total = 3295
	f := testFlow()
	form := sessionForm(o, f, "https://shop.example", stdRate, couponID(testToken, 1), false, "")
	checkSessionKeys(t, form)
	for k := range form {
		if strings.Contains(k, "shipping_options") {
			t.Errorf("form has %q", k)
		}
	}
	if form.Get("shipping_address_collection[allowed_countries][0]") != "GB" || form.Get("line_items[2][price_data][unit_amount]") != "495" ||
		form.Get("line_items[2][price_data][product_data][name]") != "Delivery: Standard" || form.Has("line_items[2][price_data][product_data][tax_code]") {
		t.Errorf("form = %v", form)
	}
	formGolden(t, "stripe_session_giftcard_delivery", form)
	f.AutoTax = true
	if got := sessionForm(o, f, "https://shop.example", stdRate, couponID(testToken, 1), false, "").Get("line_items[2][price_data][product_data][tax_code]"); got != "txcd_92010001" {
		t.Errorf("shipping tax code = %q", got)
	}
	// Free delivery adds no line.
	o.ShippingTotal = 0
	if sessionForm(o, f, "https://shop.example", stdRate, couponID(testToken, 1), false, "").Has("line_items[2][quantity]") {
		t.Error("a free delivery made a line")
	}
}

func TestStripeCreateCouponCoversTheGiftCard(t *testing.T) {
	cases := []struct {
		discount, card  int64
		code, off, name string
	}{
		{0, 5000, "", "5000", "Gift card"},
		{600, 5000, "SPRING10", "5600", "SPRING10 and gift card"},
		{600, 5000, "", "5600", "Discount and gift card"},
		{325, 0, "SPRING10", "325", "SPRING10"},
	}
	for _, c := range cases {
		h := newFakeHost(t)
		h.fetch = func(map[string]any) (string, error) {
			return `{"status":200,"body":"{\"id\":\"cart-` + testToken + `-1\"}"}`, nil
		}
		o := sessionOrder("digital")
		o.DiscountTotal, o.DiscountCode, o.GiftcardTotal = c.discount, c.code, c.card
		if _, err := stripeCreateCoupon(testFlow(), &o, 1, deadline{}); err != nil {
			t.Fatal(err)
		}
		body, _ := url.ParseQuery(h.fetches[0]["body"].(string))
		if body.Get("amount_off") != c.off || body.Get("name") != c.name {
			t.Errorf("%+v: coupon = %v", c, body)
		}
	}
}

func TestSessionFormCustomerGolden(t *testing.T) {
	f := testFlow()
	o := sessionOrder("delivery")
	o.CheckoutEmail = "member@example.com"
	form := sessionForm(o, f, "https://shop.example", stdRate, "", false, "cus_Test123")
	if form.Get("customer") != "cus_Test123" || form.Has("customer_email") {
		t.Errorf("customer %q, customer_email %v", form.Get("customer"), form.Has("customer_email"))
	}
	formGolden(t, "stripe_session_customer", form)
	if form := sessionForm(o, f, "https://shop.example", stdRate, "", false, ""); form.Has("customer") || !form.Has("customer_email") {
		t.Error("without a customer the session keeps customer_email")
	}
}

// customerHost answers the mapping read from rows (the stored id, "" for none)
// and records the Stripe calls.
func customerHost(t *testing.T, stored *string, fetch func(map[string]any) (string, error)) *fakeHost {
	h := newFakeHost(t)
	h.fetch = fetch
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlStripeCustomer:
			return `"` + *stored + `"`, nil
		case sqlStoreStripeCustomer:
			if *stored == "" {
				*stored = c.args[2].(string)
			}
		}
		return "null", nil
	}
	return h
}

func memberOrder() *orderView {
	o := sessionOrder("delivery")
	o.Subject, o.CheckoutEmail = "sub-1", "member@example.com"
	return &o
}

func TestStripeCustomerForOffOrAnonymous(t *testing.T) {
	stored := ""
	h := customerHost(t, &stored, func(map[string]any) (string, error) { return `{"status":200,"body":"{\"id\":\"cus_A1\"}"}`, nil })
	f := testFlow()
	if got := stripeCustomerFor(f, memberOrder(), deadline{}); got != "" {
		t.Errorf("setting off gave %q", got)
	}
	f.StripeCustomer = true
	o := memberOrder()
	o.Subject = ""
	if got := stripeCustomerFor(f, o, deadline{}); got != "" {
		t.Errorf("no subject gave %q", got)
	}
	if len(h.fetches) != 0 || len(h.calls) != 0 {
		t.Errorf("%d fetches, %d db calls, want none", len(h.fetches), len(h.calls))
	}
}

func TestStripeCustomerForCreatesOnce(t *testing.T) {
	stored := ""
	h := customerHost(t, &stored, func(map[string]any) (string, error) { return `{"status":200,"body":"{\"id\":\"cus_A1\"}"}`, nil })
	f := testFlow()
	f.StripeCustomer = true
	if got := stripeCustomerFor(f, memberOrder(), deadline{}); got != "cus_A1" {
		t.Fatalf("first = %q", got)
	}
	c := h.fetches[0]
	hd := c["headers"].(map[string]string)
	sum := sha256.Sum256([]byte("sub-1"))
	if c["method"] != "POST" || c["url"] != "https://api.stripe.com/v1/customers" || hd["Idempotency-Key"] != "cart-cus-"+hex.EncodeToString(sum[:])+"-test" {
		t.Errorf("call = %v", c)
	}
	if body, _ := url.ParseQuery(c["body"].(string)); body.Get("email") != "member@example.com" || len(body) != 1 {
		t.Errorf("body = %v", c["body"])
	}
	if got := stripeCustomerFor(f, memberOrder(), deadline{}); got != "cus_A1" || len(h.fetches) != 1 {
		t.Errorf("second = %q after %d fetches, want the stored one", got, len(h.fetches))
	}
	if k := customerKey("sub-1", true); strings.HasSuffix(k, "-test") || !strings.HasPrefix(k, "cart-cus-") || len(k) != len("cart-cus-")+64 {
		t.Errorf("live key = %q", k)
	}
	if !stripeLive(flow{StripeKey: "rk_live_x"}) || !stripeLive(flow{StripeKey: "sk_live_x"}) || stripeLive(flow{StripeKey: "sk_test_x"}) {
		t.Error("stripeLive is wrong")
	}
}

func TestStripeCustomerForFailsOpen(t *testing.T) {
	for name, fetch := range map[string]func(map[string]any) (string, error){
		"fetch error": func(map[string]any) (string, error) { return "", errors.New("down") },
		"refused":     func(map[string]any) (string, error) { return `{"status":402,"body":"{}"}`, nil },
		"bad id":      func(map[string]any) (string, error) { return `{"status":200,"body":"{\"id\":\"../x\"}"}`, nil },
	} {
		stored := ""
		h := customerHost(t, &stored, fetch)
		f := testFlow()
		f.StripeCustomer = true
		if got := stripeCustomerFor(f, memberOrder(), deadline{}); got != "" {
			t.Errorf("%s gave %q", name, got)
		}
		for _, c := range h.calls {
			if c.sql == sqlStoreStripeCustomer {
				t.Errorf("%s stored a customer", name)
			}
		}
	}
}

func TestSessionFormCustomerUpdate(t *testing.T) {
	f := testFlow()
	f.TaxMode, f.TaxIDs = "stripe", true
	o := sessionOrder("delivery")
	form := sessionForm(o, f, "https://shop.example", stdRate, "", false, "cus_Test123")
	for _, k := range []string{"customer_update[address]", "customer_update[shipping]", "customer_update[name]"} {
		if form.Get(k) != "auto" {
			t.Errorf("%s = %q, want auto", k, form.Get(k))
		}
	}
	form = sessionForm(sessionOrder("digital"), testFlow(), "https://shop.example", stdRate, "", false, "cus_Test123")
	for k := range form {
		if strings.HasPrefix(k, "customer_update") {
			t.Errorf("plain digital order sends %s", k)
		}
	}
	if form := sessionForm(o, f, "https://shop.example", stdRate, "", false, ""); form.Has("customer_update[address]") {
		t.Error("customer_update without a customer")
	}
}

func TestOpenSessionRefusedCustomerFallsBackToEmail(t *testing.T) {
	stored := "cus_A1"
	var sessions []url.Values
	h := customerHost(t, &stored, func(a map[string]any) (string, error) {
		body, _ := url.ParseQuery(a["body"].(string))
		sessions = append(sessions, body)
		if body.Has("customer") {
			return `{"status":400,"body":"{}"}`, nil
		}
		return `{"status":200,"body":"{\"id\":\"cs_test_1\",\"url\":\"https://checkout.stripe.com/c/pay/cs_test_1\"}"}`, nil
	})
	h.entities = func(map[string]any) (string, error) { return `{"url":"https://shop.example/checkout"}`, nil }
	f := testFlow()
	f.StripeCustomer = true
	if _, err := openSession(f, memberOrder(), stdRate, 1, deadline{}); err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[1].Has("customer") || sessions[1].Get("customer_email") != "member@example.com" || sessions[1].Has("customer_update[shipping]") {
		t.Fatalf("sessions = %v", sessions)
	}
	if k := h.fetches[1]["headers"].(map[string]string)["Idempotency-Key"]; k != sessionKey(testToken, 1)+"-e" {
		t.Errorf("fallback key %q", k)
	}
	var dropped, saved bool
	for _, c := range h.calls {
		dropped = dropped || c.sql == sqlDropStripeCustomer
		saved = saved || c.sql == sqlStoreSession
	}
	if !dropped || !saved {
		t.Errorf("dropped=%v stored=%v", dropped, saved)
	}
}
