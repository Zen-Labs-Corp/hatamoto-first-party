package main

import (
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// checkoutRig is a fake host with a signed-in customer (id 5), Stripe keys,
// and a scripted start statement.
type checkoutRig struct {
	*bookRig
	stripe *stripeFake
	start  string // what startCheckoutSQL answers (JSON)
	open   string // what openCheckoutOfSQL answers
}

const okStart = `{"reason":"ok","purchase_id":31,"booking_id":32,"kind":"pack","price_id":"price_pack","email":"a@example.test","stripe_customer":""}`

func newCheckoutRig(t *testing.T) *checkoutRig {
	t.Helper()
	fixedNow(t, time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC))
	r := &checkoutRig{bookRig: newBookRig(t), start: okStart, open: "null"}
	r.withStripeSettings()
	r.stripe = useStripe(t)
	r.stripe.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`}
	inner := r.answer
	r.answer = func(c call) (string, error) {
		switch {
		case c.sql == startCheckoutSQL:
			return r.start, nil
		case c.sql == openCheckoutOfSQL:
			return r.open, nil
		case c.sql == releasePurchaseSQL:
			return `{"released":true,"bookings":1}`, nil
		}
		return inner(c)
	}
	// the csrf of the rig was made with the key before the settings changed: unchanged
	return r
}

func TestCheckoutIgnoresTamperedFields(t *testing.T) {
	clean := newCheckoutRig(t)
	if res := clean.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}}); res.Status != http.StatusSeeOther {
		t.Fatalf("clean: %d", res.Status)
	}
	if len(clean.stripe.calls) != 1 {
		t.Fatalf("%d Stripe calls", len(clean.stripe.calls))
	}
	want := clean.stripe.calls[0].form()

	dirty := newCheckoutRig(t)
	dirty.post("/checkout", url.Values{
		"product": {"4"}, "session": {"7"}, "price": {"1"}, "amount": {"1"}, "unit_amount": {"1"}, "currency": {"USD"},
		"price_id": {"price_evil"}, "line_items[0][price]": {"price_evil"}, "line_items[0][quantity]": {"99"},
		"mode": {"subscription"}, "success_url": {"https://evil.example.test/"}, "customer_email": {"evil@example.test"},
	})
	if len(dirty.stripe.calls) != 1 {
		t.Fatalf("%d Stripe calls", len(dirty.stripe.calls))
	}
	if got := dirty.stripe.calls[0].form(); !reflect.DeepEqual(got, want) {
		t.Errorf("forms differ:\nclean %v\ndirty %v", want, got)
	}
	if want.Get("line_items[0][price]") != "price_pack" || want.Get("line_items[0][quantity]") != "1" {
		t.Errorf("form %v", want)
	}
}

func TestCheckoutRefusesProduct(t *testing.T) {
	for _, reason := range []string{"product", "closed", "busy"} {
		r := newCheckoutRig(t)
		r.start = `{"reason":"` + reason + `"}`
		res := r.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}})
		if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?product=4&session=7&step=pay" {
			t.Errorf("%s: %d %q", reason, res.Status, res.Headers["Location"])
		}
		if len(r.stripe.calls) != 0 {
			t.Errorf("%s: %d Stripe calls", reason, len(r.stripe.calls))
		}
	}
}

func TestCheckoutRedirects(t *testing.T) {
	for _, c := range []struct {
		reason, session, want string
	}{
		{"terms", "7", "/book?session=7&step=terms"}, {"full", "7", "/book?session=7&step=waitlist"},
		{"already", "7", "/book?session=7&step=booked"}, {"open", "7", "/book?product=4&session=7&step=pay"},
		{"intro", "", "/pricing?product=4"}, {"ok", "", "/pricing?product=4"},
	} {
		r := newCheckoutRig(t)
		r.start = `{"reason":"` + c.reason + `","purchase_id":31,"kind":"pack","price_id":"price_pack"}`
		form := url.Values{"product": {"4"}}
		if c.session != "" {
			form.Set("session", c.session)
		}
		res := r.post("/checkout", form)
		if res.Status != http.StatusSeeOther || res.Headers["Location"] != c.want {
			t.Errorf("%s: %d %q, want %q", c.reason, res.Status, res.Headers["Location"], c.want)
		}
		if res.Headers["Cache-Control"] != "private, no-store" {
			t.Errorf("%s: Cache-Control %q", c.reason, res.Headers["Cache-Control"])
		}
	}
}

func TestCheckoutUnconfigured(t *testing.T) {
	for _, doc := range []string{`{}`, `{"stripe_secret_key":"` + testStripeKey + `"}`} {
		r := newCheckoutRig(t)
		r.settings = doc
		res := r.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}})
		if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?product=4&session=7&step=pay" {
			t.Errorf("%s: %d %q", doc, res.Status, res.Headers["Location"])
		}
		if len(r.stripe.calls) != 0 || len(r.logs) != 0 || r.writes("claim_seq") != 0 {
			t.Errorf("%s: %d fetches, %d logs, %d starts", doc, len(r.stripe.calls), len(r.logs), r.writes("claim_seq"))
		}
	}
}

func TestCheckoutIntroRefused(t *testing.T) {
	r := newCheckoutRig(t)
	r.start = `{"reason":"intro"}`
	r.post("/checkout", url.Values{"product": {"3"}})
	if len(r.stripe.calls) != 0 {
		t.Errorf("%d Stripe calls for a refused intro", len(r.stripe.calls))
	}
}

func TestCheckoutPaymentForm(t *testing.T) {
	r := newCheckoutRig(t)
	r.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}})
	f := r.stripe.calls[0]
	v := f.form()
	if v.Get("mode") != "payment" || v.Get("customer_creation") != "always" || v.Get("customer_email") != "a@example.test" || v.Has("customer") {
		t.Errorf("form %v", v)
	}
	if got, want := v.Get("expires_at"), strconv.FormatInt(now().Add(31*time.Minute).Unix(), 10); got != want {
		t.Errorf("expires_at %s, want %s", got, want)
	}
	for _, k := range []string{"metadata[cb_purchase]", "payment_intent_data[metadata][cb_purchase]"} {
		if v.Get(k) != "31" {
			t.Errorf("%s = %q", k, v.Get(k))
		}
	}
	if m := markerOf(testOrigin); m == "" || v.Get("metadata[cb_site]") != m || v.Get("payment_intent_data[metadata][cb_site]") != m {
		t.Errorf("cb_site %q, want %q", v.Get("metadata[cb_site]"), m)
	}
	if v.Get("payment_intent_data[metadata][cb_booking]") != "32" || v.Get("payment_intent_data[metadata][cb_customer]") != "5" || v.Get("client_reference_id") != "31" {
		t.Errorf("form %v", v)
	}
	for k := range v {
		if strings.HasPrefix(k, "subscription_data") {
			t.Errorf("subscription key %s in a payment form", k)
		}
	}
	want := testOrigin + "/book?session=7&step=pay&product=4"
	if v.Get("success_url") != want || v.Get("cancel_url") != want {
		t.Errorf("urls %q %q, want %q", v.Get("success_url"), v.Get("cancel_url"), want)
	}
	if f.headers["Idempotency-Key"] == "" || f.headers["Authorization"] != "Bearer "+testStripeKey {
		t.Errorf("headers %v", f.headers)
	}
	if r.writes("UPDATE cb_purchases SET stripe_checkout_id") != 1 {
		t.Error("the Checkout link was not stored")
	}
}

func TestCheckoutSubscriptionForm(t *testing.T) {
	r := newCheckoutRig(t)
	r.start = `{"reason":"ok","purchase_id":31,"kind":"membership","price_id":"price_plan","email":"a@example.test","stripe_customer":"cus_1"}`
	r.post("/checkout", url.Values{"product": {"5"}})
	v := r.stripe.calls[0].form()
	if v.Get("mode") != "subscription" || v.Get("subscription_data[metadata][cb_purchase]") != "31" || v.Get("customer") != "cus_1" ||
		v.Has("customer_email") || v.Has("customer_creation") || v.Get("line_items[0][price]") != "price_plan" {
		t.Errorf("form %v", v)
	}
	for k := range v {
		if strings.HasPrefix(k, "payment_intent_data") {
			t.Errorf("payment key %s in a subscription form", k)
		}
	}
	if v.Has("metadata[cb_booking]") {
		t.Error("a booking id without a class")
	}
	if v.Get("success_url") != testOrigin+"/pricing?product=5&step=paid" || v.Get("cancel_url") != testOrigin+"/pricing?product=5" {
		t.Errorf("urls %q %q", v.Get("success_url"), v.Get("cancel_url"))
	}
}

func TestCheckoutStripeDownReleases(t *testing.T) {
	r := newCheckoutRig(t)
	r.stripe.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"500", `{"error":"` + testStripeKey + ` a@example.test"}`}
	res := r.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}})
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/book?product=4&session=7&step=pay" {
		t.Errorf("%d %q", res.Status, res.Headers["Location"])
	}
	if r.writes("UPDATE cb_purchases SET status = 'expired'") != 1 || r.writes("UPDATE cb_purchases SET stripe_checkout_id") != 0 {
		t.Error("the purchase was not released, or a link was stored")
	}
	for _, l := range r.logs {
		if strings.Contains(l, testStripeKey) || strings.Contains(l, "example.test") || strings.Contains(l, "payment provider") {
			t.Errorf("log %q", l)
		}
	}
	if len(r.logs) != 1 {
		t.Errorf("logs %v", r.logs)
	}
}

func TestCheckoutBadURLReleases(t *testing.T) {
	for _, body := range []string{
		`{"id":"cs_test_1","url":"https://evil.example.test/pay"}`, `{"id":"cs_test_1","url":"http://checkout.stripe.com/c/pay"}`,
		`{"id":"cs/../1","url":"https://checkout.stripe.com/c/pay/x"}`, `{"id":"","url":"https://checkout.stripe.com/c/pay/x"}`, `{}`,
	} {
		r := newCheckoutRig(t)
		r.stripe.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", body}
		res := r.post("/checkout", url.Values{"product": {"4"}})
		if res.Status != http.StatusSeeOther || !strings.HasPrefix(res.Headers["Location"], "/") {
			t.Errorf("%s: %d %q", body, res.Status, res.Headers["Location"])
		}
		if r.writes("UPDATE cb_purchases SET status = 'expired'") != 1 || r.writes("UPDATE cb_purchases SET stripe_checkout_id") != 0 {
			t.Errorf("%s: released or stored wrongly", body)
		}
	}
}

func TestCheckoutNoSiteOriginReleases(t *testing.T) {
	r := newCheckoutRig(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if m, ok := args.(map[string]any); ok && m["path"] == "/book" {
			return &sdk.HostError{Code: sdk.ErrNotFound}
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	// A post without an Origin header passes the form rules; with no site
	// origin known there is nowhere to send the customer back from Stripe.
	form := url.Values{"product": {"4"}, "csrf": {r.csrf}}
	req := publicReq("POST", "/checkout", nil, form, map[string]string{sessionCookieName: r.cookie})
	delete(req.Headers, "origin")
	res, _ := serve(req)
	if res.Status != http.StatusSeeOther || len(r.stripe.calls) != 0 {
		t.Errorf("status %d, %d Stripe calls", res.Status, len(r.stripe.calls))
	}
	if r.writes("UPDATE cb_purchases SET status = 'expired'") != 1 {
		t.Error("the purchase was not released")
	}
}

func TestCheckoutNoOffsiteLocation(t *testing.T) {
	r := newCheckoutRig(t)
	for _, form := range []url.Values{
		{"product": {"4"}}, {"product": {"4"}, "session": {"7"}}, {"product": {"4"}, "success_url": {"https://evil.example.test"}, "next": {"//evil.example.test"}},
		{"product": {"4"}, "action": {"abandon"}},
	} {
		res := r.post("/checkout", form)
		if loc := res.Headers["Location"]; res.Status != http.StatusSeeOther || !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") || strings.Contains(loc, "stripe") {
			t.Errorf("%v: %d %q", form, res.Status, loc)
		}
	}
}

func TestCheckoutForeignOrigin403(t *testing.T) {
	r := newCheckoutRig(t)
	req := publicReq("POST", "/checkout", nil, url.Values{"product": {"4"}, "csrf": {r.csrf}}, map[string]string{sessionCookieName: r.cookie})
	req.Headers["origin"] = "https://elsewhere.example.test"
	if res, _ := serve(req); res.Status != http.StatusForbidden {
		t.Errorf("status %d", res.Status)
	}
	if len(r.stripe.calls) != 0 || r.writes("claim_seq") != 0 {
		t.Error("work done for a foreign origin")
	}
}

func TestCheckoutBadCsrf403(t *testing.T) {
	r := newCheckoutRig(t)
	if res := r.post("/checkout", url.Values{"product": {"4"}, "csrf": {"nope"}}); res.Status != http.StatusForbidden {
		t.Errorf("status %d", res.Status)
	}
	res, _ := serve(publicReq("POST", "/checkout", nil, url.Values{"product": {"4"}, "session": {"7"}, "csrf": {r.csrf}}, nil))
	if res.Status != http.StatusSeeOther || !strings.HasPrefix(res.Headers["Location"], "/signin") {
		t.Errorf("no session: %d %q", res.Status, res.Headers["Location"])
	}
	if len(r.stripe.calls) != 0 {
		t.Error("a Stripe call without a session")
	}
}

func TestCheckoutBadInput(t *testing.T) {
	r := newCheckoutRig(t)
	for _, form := range []url.Values{
		{}, {"product": {"0"}}, {"product": {"x"}}, {"product": {"4"}, "session": {"x"}}, {"product": {"4"}, "action": {"refund"}},
	} {
		if res := r.post("/checkout", form); res.Status != http.StatusBadRequest {
			t.Errorf("%v: %d, want 400", form, res.Status)
		}
	}
}

func TestCheckoutAbandon(t *testing.T) {
	r := newCheckoutRig(t)
	r.open = `{"purchase_id":31,"checkout_id":"cs_test_9"}`
	r.stripe.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_9/expire"] = [2]string{"200", `{}`}
	res := r.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}, "action": {"abandon"}})
	if res.Status != http.StatusSeeOther {
		t.Fatalf("%d", res.Status)
	}
	if len(r.stripe.calls) != 1 || !strings.HasSuffix(r.stripe.calls[0].url, "/cs_test_9/expire") {
		t.Fatalf("calls %+v", r.stripe.calls)
	}
	if r.writes("UPDATE cb_purchases SET status = 'expired'") != 1 {
		t.Error("not released after Stripe expired the session")
	}
	// Stripe refuses a session that was paid: nothing is released
	r2 := newCheckoutRig(t)
	r2.open = r.open
	r2.stripe.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_9/expire"] = [2]string{"400", `{"error":"complete"}`}
	r2.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}, "action": {"abandon"}})
	if r2.writes("UPDATE cb_purchases SET status = 'expired'") != 0 {
		t.Error("released although Stripe refused to expire the session")
	}
	// nothing open: no Stripe call
	r3 := newCheckoutRig(t)
	r3.post("/checkout", url.Values{"product": {"4"}, "session": {"7"}, "action": {"abandon"}})
	if len(r3.stripe.calls) != 0 {
		t.Error("a Stripe call without an open checkout")
	}
}

func TestCheckoutSQLGuardWords(t *testing.T) {
	assertGuardWords(t, openCheckoutOfSQL)
}
