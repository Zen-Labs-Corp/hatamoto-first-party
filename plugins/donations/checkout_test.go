package main

import (
	"html"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const testSite = "https://example.org"

// checkoutEnv is a fake host with Stripe keys set, the site origin known, a
// published campaign entry and a page, and a fake Stripe that answers a create.
func checkoutEnv(t *testing.T, extra string) (*fakeHost, *stripeFake) {
	t.Helper()
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"` + extra + `}`
	h.entities = func(fn string, a map[string]any) (string, error) {
		switch a["path"] {
		case "/donate":
			return `{"url":"` + testSite + `/donate"}`, nil
		case "/about":
			return `{"schema_slug":"page","name":"About","attributes":{"goal_amount":1}}`, nil
		case "/appeals/roof":
			return `{"schema_slug":"campaign","name":"Roof","attributes":{"goal_amount":5000}}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no"}
	}
	h.answer = func(c call) (string, error) { return `{"id":7}`, nil }
	f := useStripe(t)
	f.answers[createURL] = [2]string{"200", `{"id":"cs_test_a1","url":"https://checkout.stripe.com/c/pay/cs_test_a1"}`}
	return h, f
}

func post(body string) sdk.HTTPResponse {
	return serveCheckout(formReq(body, map[string]string{"Origin": testSite}))
}

func goodBody(extra url.Values) string {
	v := url.Values{"freq": {"one_off"}, "amount": {"25"}, "for": {""}, "email": {"donor@example.org"},
		"first_name": {"Ada"}, "last_name": {"Lovelace"}}
	for k, x := range extra {
		v[k] = x
	}
	return v.Encode()
}

func refused(t *testing.T, res sdk.HTTPResponse, status int, text string) {
	t.Helper()
	if res.Status != status {
		t.Fatalf("status %d, want %d: %.200s", res.Status, status, res.Body)
	}
	if !strings.HasPrefix(res.Headers["Content-Type"], "text/html") || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("headers %v", res.Headers)
	}
	if !strings.Contains(res.Body, text) {
		t.Errorf("body lacks %q: %s", text, res.Body)
	}
	for _, bad := range []string{"<script", "style="} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("refused page holds %q", bad)
		}
	}
	if !strings.Contains(res.Body, `role="alert"`) || !strings.Contains(res.Body, "Back to the form") || !strings.Contains(res.Body, `lang="en"`) {
		t.Errorf("refused page lacks its parts: %s", res.Body)
	}
}

func TestCheckoutKeysMissing(t *testing.T) {
	h, f := checkoutEnv(t, "")
	h.settings = `{}`
	res := post(goodBody(nil))
	if res.Status != 303 || res.Headers["Location"] != "/donate" || len(f.calls) != 0 || len(h.calls) != 0 {
		t.Errorf("res %+v, %d fetches, %d db calls", res, len(f.calls), len(h.calls))
	}
}

func TestCheckoutRefusesBadRequests(t *testing.T) {
	checkoutEnv(t, "")
	if res := serveCheckout(formReq("a=1", map[string]string{"Content-Type": "application/json", "Origin": testSite})); res.Status != 415 {
		t.Errorf("json: %d", res.Status)
	}
	if res := serveCheckout(formReq(goodBody(nil), map[string]string{"Origin": "https://evil.example"})); res.Status != 403 {
		t.Errorf("origin: %d", res.Status)
	}
	if res := post("a=" + strings.Repeat("x", 17<<10)); res.Status != 413 {
		t.Errorf("big: %d", res.Status)
	}
}

func TestCheckoutHoneypot(t *testing.T) {
	h, f := checkoutEnv(t, "")
	res := post(goodBody(url.Values{"website": {"http://spam.example"}}))
	if res.Status != 303 || res.Headers["Location"] != "/donate" {
		t.Errorf("res %+v", res)
	}
	if len(h.calls) != 0 || len(h.kv) != 0 || len(f.calls) != 0 {
		t.Errorf("db %d kv %d fetch %d", len(h.calls), len(h.kv), len(f.calls))
	}
}

func TestCheckoutClampsOtherAmount(t *testing.T) {
	for amount, want := range map[string]string{"0.5": "100", "20000": "1000000", "25.50": "2550"} {
		h, f := checkoutEnv(t, "")
		res := post(goodBody(url.Values{"amount": {"other"}, "other_amount": {amount}}))
		if res.Status != 303 {
			t.Fatalf("%s: %d %s", amount, res.Status, res.Body)
		}
		if got := f.calls[0].form().Get("line_items[0][price_data][unit_amount]"); got != want {
			t.Errorf("amount %s: unit_amount %s, want %s", amount, got, want)
		}
		if got := h.calls[0].args[5]; got != mustInt(want) {
			t.Errorf("amount %s: stored %v, want %s", amount, got, want)
		}
	}
}

func mustInt(s string) int64 {
	n, _ := toMinor(s, "JPY")
	return n
}

func TestCheckoutValidation(t *testing.T) {
	cases := []struct {
		name  string
		extra url.Values
		text  string
	}{
		{"bad amount", url.Values{"amount": {"abc"}}, "Enter an amount, for example 25."},
		{"empty amount", url.Values{"amount": {""}}, "Enter an amount"},
		{"other without value", url.Values{"amount": {"other"}}, "Enter an amount"},
		{"page designation", url.Values{"for": {"/about"}}, "This gift destination is not available."},
		{"unpublished entry", url.Values{"for": {"/draft"}}, "This gift destination is not available."},
		{"unknown fund", url.Values{"for": {"fund:nope"}}, "This gift destination is not available."},
		{"weekly off", url.Values{"freq": {"weekly"}}, "This gift frequency is not available."},
		{"unknown frequency", url.Values{"freq": {"daily"}}, "This gift frequency is not available."},
		{"bad email", url.Values{"email": {"not-an-email"}}, "Enter your email address, for your receipt."},
		{"missing email", url.Values{"email": {""}}, "Enter your email address"},
	}
	for _, c := range cases {
		h, f := checkoutEnv(t, "")
		res := post(goodBody(c.extra))
		refused(t, res, 400, c.text)
		if len(f.calls) != 0 || len(h.calls) != 0 || len(h.kv) != 0 {
			t.Errorf("%s: reached db or Stripe (fetch %d, db %d, kv %d)", c.name, len(f.calls), len(h.calls), len(h.kv))
		}
	}
}

func TestCheckoutListsEveryError(t *testing.T) {
	checkoutEnv(t, "")
	res := post(goodBody(url.Values{"amount": {"x"}, "email": {"x"}, "freq": {"weekly"}, "for": {"fund:nope"}}))
	refused(t, res, 400, "gift frequency")
	if strings.Count(res.Body, "<li>") != 4 {
		t.Errorf("want 4 messages: %s", res.Body)
	}
	i, j := strings.Index(res.Body, "frequency"), strings.Index(res.Body, "Enter an amount")
	k, l := strings.Index(res.Body, "destination"), strings.Index(res.Body, "email address")
	if !(i < j && j < k && k < l) {
		t.Errorf("errors are not in field order: %s", res.Body)
	}
}

func TestCheckoutEscapesEcho(t *testing.T) {
	checkoutEnv(t, "")
	res := post(goodBody(url.Values{"amount": {`"><script>alert(1)</script>`}}))
	refused(t, res, 400, "Enter an amount")
	if strings.Contains(res.Body, "alert(1)</script>") || !strings.Contains(res.Body, "&amp;") {
		t.Errorf("echo is not escaped: %s", res.Body)
	}
}

func TestCheckoutCap(t *testing.T) {
	_, f := checkoutEnv(t, `,"max_sessions_per_minute":1`)
	if res := post(goodBody(nil)); res.Status != 303 {
		t.Fatalf("first post: %d", res.Status)
	}
	res := post(goodBody(nil))
	refused(t, res, 429, "try again in a minute")
	if len(f.calls) != 1 {
		t.Errorf("%d Stripe calls, want 1", len(f.calls))
	}
}

func TestCheckoutCapFailsOpen(t *testing.T) {
	h, f := checkoutEnv(t, "")
	inner := callHost
	callHost = func(fn string, a, out any) error {
		if fn == sdk.FnKVGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "kv down"}
		}
		return inner(fn, a, out)
	}
	t.Cleanup(func() { callHost = inner })
	if res := post(goodBody(nil)); res.Status != 303 || len(f.calls) != 1 {
		t.Errorf("kv outage lost the gift: %d, %d fetches", res.Status, len(f.calls))
	}
	if len(h.logs) != 1 || h.logs[0] != "donations cap unavailable" {
		t.Errorf("logs %v", h.logs)
	}
}

func TestCheckoutRefusesOtherStripeAddresses(t *testing.T) {
	for _, u := range []string{"https://billing.stripe.com/p/x", "https://evil.example/pay", "https://checkout.stripe.com/x y"} {
		_, f := checkoutEnv(t, "")
		f.answers[createURL] = [2]string{"200", `{"id":"cs_test_a1","url":"` + u + `"}`}
		res := post(goodBody(nil))
		if res.Status != 502 || res.Headers["Location"] != "" {
			t.Errorf("%q: %d %v", u, res.Status, res.Headers)
		}
		if !strings.Contains(res.Body, html.EscapeString(msgProvider)) || !strings.Contains(res.Body, "Back to the form") || strings.Contains(res.Body, u) {
			t.Errorf("%q: body %s", u, res.Body)
		}
	}
}

func TestCheckoutGoodPost(t *testing.T) {
	h, f := checkoutEnv(t, "")
	res := post(goodBody(url.Values{"news": {"on"}, "tribute": {"In memory of Sam"}}))
	if res.Status != 303 || res.Headers["Location"] != "https://checkout.stripe.com/c/pay/cs_test_a1" || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("res %+v", res)
	}
	if len(f.calls) != 1 {
		t.Fatalf("%d fetches", len(f.calls))
	}
	form := f.calls[0].form()
	if form.Get("mode") != "payment" || form.Get("submit_type") != "donate" ||
		form.Get("line_items[0][price_data][unit_amount]") != "2500" ||
		form.Get("line_items[0][price_data][currency]") != "gbp" ||
		form.Get("line_items[0][price_data][product_data][name]") != "Gift to Where most needed" ||
		form.Get("line_items[0][quantity]") != "1" || form.Get("metadata[gift_id]") != "7" ||
		form.Get("customer_email") != "donor@example.org" ||
		form.Get("success_url") != testSite+"/donate/thanks?session_id={CHECKOUT_SESSION_ID}" {
		t.Errorf("form = %v", form)
	}
	if got := form.Get("cancel_url"); got != testSite+"/donate?amount=25.00&for=&freq=one_off" {
		t.Errorf("cancel_url = %q", got)
	}
	if len(h.calls) != 2 {
		t.Fatalf("%d db calls", len(h.calls))
	}
	ins := h.calls[0]
	want := []any{"donor@example.org", true, "Ada", "Lovelace", "In memory of Sam", int64(2500), "GBP", "fund", "where_most_needed", "Where most needed", "one_off"}
	for i, w := range want {
		if ins.args[i] != w {
			t.Errorf("insert arg %d = %v, want %v", i+1, ins.args[i], w)
		}
	}
	assertGuardWords(t, ins.sql)
	up := h.calls[1]
	if !strings.HasPrefix(up.sql, "UPDATE gifts") || up.args[0] != int64(7) || up.args[1] != "cs_test_a1" ||
		up.args[2] != "https://checkout.stripe.com/c/pay/cs_test_a1" {
		t.Errorf("update = %+v", up)
	}
	assertGuardWords(t, up.sql)
	if len(h.logs) != 0 {
		t.Errorf("logs %v", h.logs)
	}
}

func TestCheckoutEntryDesignation(t *testing.T) {
	h, f := checkoutEnv(t, "")
	res := post(goodBody(url.Values{"for": {"/appeals/roof"}}))
	if res.Status != 303 {
		t.Fatalf("res %+v", res)
	}
	if got := f.calls[0].form().Get("line_items[0][price_data][product_data][name]"); got != "Gift to Roof" {
		t.Errorf("name %q", got)
	}
	if h.calls[0].args[7] != "entry" || h.calls[0].args[8] != "/appeals/roof" {
		t.Errorf("args %v", h.calls[0].args)
	}
}

func TestCheckoutStripeDown(t *testing.T) {
	for status, want := range map[string]int{"503": 503, "429": 503, "402": 502} {
		h, f := checkoutEnv(t, "")
		f.answers[createURL] = [2]string{status, `{"error":{"message":"sk_test_leak"}}`}
		res := post(goodBody(nil))
		refused(t, res, want, "Payments are not available right now.")
		if strings.Contains(res.Body, "leak") {
			t.Error("provider text reached the page")
		}
		// A refusal (402) drops the pending gift; an outage keeps it for cron to expire. Never an attach.
		wantCalls := 1
		if status == "402" {
			wantCalls = 2
			if !strings.Contains(h.calls[1].sql, "DELETE FROM gifts") {
				t.Errorf("%s: second statement %q", status, h.calls[1].sql)
			}
		}
		if len(h.calls) != wantCalls {
			t.Errorf("%s: %d db calls", status, len(h.calls))
		}
		for _, l := range h.logs {
			if strings.Contains(l, "leak") || strings.Contains(l, testStripeKey) {
				t.Errorf("log %q", l)
			}
		}
	}
}

func TestCheckoutStoreFails(t *testing.T) {
	h, f := checkoutEnv(t, "")
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "db"} }
	refused(t, post(goodBody(nil)), 503, "Payments are not available right now.")
	if len(f.calls) != 0 {
		t.Error("Stripe was called without a stored gift")
	}
}

func TestServeRoutes(t *testing.T) {
	checkoutEnv(t, "")
	req := formReq(goodBody(nil), map[string]string{"Origin": testSite})
	if res, err := serve(req); err != nil || res.Status != 303 {
		t.Errorf("serve POST /checkout: %+v, %v", res, err)
	}
	req.Pattern = "/nope"
	if res, _ := serve(req); res.Status != 404 {
		t.Errorf("unknown route: %d", res.Status)
	}
}

// The consent choice must not reach the donor row before the gift is paid.
func TestCheckoutStoresConsentOnGiftOnly(t *testing.T) {
	h, _ := checkoutEnv(t, "")
	post(goodBody(url.Values{"news": {"on"}}))
	ins := h.calls[0]
	donor, gift, _ := strings.Cut(ins.sql, "INSERT INTO gifts")
	if strings.Contains(donor, "marketing_consent") || !strings.Contains(gift, "marketing_consent") || ins.args[1] != true {
		t.Errorf("consent must be stored on the gift only: %s", ins.sql)
	}
}

func TestCheckoutRecurringSession(t *testing.T) {
	cases := []struct{ freq, extra, interval string }{
		{"monthly", "", "month"},
		{"yearly", "", "year"},
		{"weekly", `,"frequencies":["weekly","one_off"]`, "week"},
	}
	for _, c := range cases {
		h, f := checkoutEnv(t, c.extra)
		res := post(goodBody(url.Values{"freq": {c.freq}}))
		if res.Status != 303 || len(f.calls) != 1 {
			t.Fatalf("%s: res %+v, %d fetches", c.freq, res, len(f.calls))
		}
		form := f.calls[0].form()
		if form.Get("mode") != "subscription" || form.Get("line_items[0][price_data][recurring][interval]") != c.interval ||
			form.Get("subscription_data[metadata][gift_id]") != "7" || form.Get("line_items[0][price_data][unit_amount]") != "2500" ||
			form.Get("customer_email") != "donor@example.org" {
			t.Errorf("%s: form = %v", c.freq, form)
		}
		for _, k := range []string{"submit_type", "customer_creation", "customer"} {
			if _, ok := form[k]; ok {
				t.Errorf("%s: form has %s", c.freq, k)
			}
		}
		if got := form.Get("cancel_url"); got != testSite+"/donate?amount=25.00&for=&freq="+c.freq {
			t.Errorf("%s: cancel_url = %q", c.freq, got)
		}
		if got := h.calls[0].args[10]; got != c.freq {
			t.Errorf("%s: insert frequency arg = %v", c.freq, got)
		}
	}
}

func TestCheckoutRecurringKnownCustomer(t *testing.T) {
	h, f := checkoutEnv(t, "")
	h.answer = func(c call) (string, error) { return `{"id":7,"customer":"cus_abc123"}`, nil }
	if res := post(goodBody(url.Values{"freq": {"monthly"}})); res.Status != 303 {
		t.Fatalf("res %+v", res)
	}
	form := f.calls[0].form()
	if form.Get("customer") != "cus_abc123" {
		t.Errorf("form = %v", form)
	}
	if _, ok := form["customer_email"]; ok {
		t.Error("customer and customer_email are both sent")
	}
}

func TestCheckoutStaleCustomerFallsBackToEmail(t *testing.T) {
	h, f := checkoutEnv(t, "")
	h.answer = func(c call) (string, error) { return `{"id":7,"customer":"cus_test_old"}`, nil }
	f.answer = func(c fetched) ([2]string, bool) {
		if c.form().Get("customer") != "" {
			return [2]string{"400", `{"error":{"code":"resource_missing"}}`}, true
		}
		return [2]string{}, false
	}
	if res := post(goodBody(url.Values{"freq": {"monthly"}})); res.Status != 303 {
		t.Fatalf("res %+v", res)
	}
	if len(f.calls) != 2 {
		t.Fatalf("%d stripe calls", len(f.calls))
	}
	retry := f.calls[1]
	if retry.form().Get("customer") != "" || retry.form().Get("customer_email") != "donor@example.org" {
		t.Errorf("retry form = %v", retry.form())
	}
	if retry.headers["Idempotency-Key"] == f.calls[0].headers["Idempotency-Key"] {
		t.Error("retry reuses the idempotency key")
	}
	cleared := false
	for _, c := range h.calls {
		if strings.Contains(c.sql, "stripe_customer_id = NULL") {
			cleared = true
		}
	}
	if !cleared {
		t.Error("stale customer id not cleared")
	}
}

func TestCheckoutOtherRefusalKeepsCustomer(t *testing.T) {
	h, f := checkoutEnv(t, "")
	h.answer = func(c call) (string, error) { return `{"id":7,"customer":"cus_test_old"}`, nil }
	f.answer = func(c fetched) ([2]string, bool) {
		return [2]string{"400", `{"error":{"code":"parameter_invalid_integer"}}`}, true
	}
	if res := post(goodBody(url.Values{"freq": {"monthly"}})); res.Status == 303 {
		t.Fatalf("res %+v", res)
	}
	if len(f.calls) != 1 {
		t.Errorf("%d stripe calls, want no retry", len(f.calls))
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "stripe_customer_id = NULL") {
			t.Error("customer id cleared on an unrelated refusal")
		}
	}
}

func TestCheckoutGiftAidOffStoresNothing(t *testing.T) {
	h, _ := checkoutEnv(t, "")
	res := post(goodBody(url.Values{"gift_aid": {"on"}, "house": {"12"}, "postcode": {"SW1A 1AA"}}))
	if res.Status != 303 {
		t.Fatalf("res %+v", res)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "giftaid_declarations") {
			t.Errorf("declaration stored with the switch off: %s", c.sql)
		}
	}
	if ins := h.calls[0]; ins.sql != insertGiftSQL || len(ins.args) != 11 {
		t.Errorf("insert = %d args", len(ins.args))
	}
}

func TestCheckoutGiftAidValidation(t *testing.T) {
	cases := []struct {
		name  string
		extra url.Values
		text  string
	}{
		{"no first name", url.Values{"first_name": {" "}, "house": {"12"}, "postcode": {"SW1A 1AA"}}, msgGAName},
		{"no last name", url.Values{"last_name": {""}, "house": {"12"}, "postcode": {"SW1A 1AA"}}, msgGAName},
		{"no house", url.Values{"postcode": {"SW1A 1AA"}}, msgGAHouse},
		{"short postcode", url.Values{"house": {"12"}, "postcode": {"SW1A"}}, msgGAPostcode},
		{"digits postcode", url.Values{"house": {"12"}, "postcode": {"12345"}}, msgGAPostcode},
		{"no postcode", url.Values{"house": {"12"}}, msgGAPostcode},
	}
	for _, c := range cases {
		h, f := checkoutEnv(t, `,"gift_aid_enabled":true`)
		c.extra.Set("gift_aid", "on")
		res := post(goodBody(c.extra))
		refused(t, res, 400, c.text)
		if len(h.calls) != 0 || len(f.calls) != 0 {
			t.Errorf("%s: stored or reached Stripe", c.name)
		}
	}
	checkoutEnv(t, `,"gift_aid_enabled":true`)
	res := post(goodBody(url.Values{"gift_aid": {"on"}, "first_name": {""}, "postcode": {"1"}}))
	refused(t, res, 400, msgGAName)
	for _, m := range []string{msgGAName, msgGAHouse, msgGAPostcode} {
		if !strings.Contains(res.Body, m) {
			t.Errorf("body lacks %q", m)
		}
	}
}

func TestCheckoutGiftAidDeclared(t *testing.T) {
	h, _ := checkoutEnv(t, `,"gift_aid_enabled":true,"receipt_sender_name":"Riverside Trust"`)
	res := post(goodBody(url.Values{"gift_aid": {"on"}, "house": {" 12a "}, "postcode": {"sw1a1aa"}, "gift_aid_text": {"posted"}, "gift_aid_scope": {"this_gift"}}))
	if res.Status != 303 {
		t.Fatalf("res %+v", res)
	}
	ins := h.calls[0]
	if ins.sql != insertGiftDeclaredSQL || len(ins.args) != 15 {
		t.Fatalf("insert: %d args", len(ins.args))
	}
	if ins.args[11] != "12a" || ins.args[12] != "SW1A 1AA" || ins.args[13] != "enduring" ||
		ins.args[14] != (settings{ReceiptSender: "Riverside Trust", GiftAidScope: "enduring"}).giftAidWording() {
		t.Errorf("declaration args = %v", ins.args[11:])
	}
	assertGuardWords(t, insertGiftDeclaredSQL)
	if len(h.calls) != 2 {
		t.Errorf("%d db calls", len(h.calls))
	}
}

func TestCheckoutGiftAidNotTicked(t *testing.T) {
	h, _ := checkoutEnv(t, `,"gift_aid_enabled":true`)
	post(goodBody(url.Values{"house": {"12"}, "postcode": {"bad"}}))
	if ins := h.calls[0]; ins.sql != insertGiftSQL {
		t.Errorf("unticked used %s", ins.sql)
	}
}

func TestNormPostcode(t *testing.T) {
	for in, want := range map[string]string{"EC1A 1BB": "EC1A 1BB", "W1A 0AX": "W1A 0AX", " m11ae": "M1 1AE", "b33  8th": "B33 8TH", "CR2 6XH": "CR2 6XH", "DN551PT": "DN55 1PT"} {
		if got, ok := normPostcode(in); !ok || got != want {
			t.Errorf("%q = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "X", "SW1A 1A", "1AA SW1", "GIR 0AA", "SW1A 1AAA"} {
		if got, ok := normPostcode(in); ok {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}
