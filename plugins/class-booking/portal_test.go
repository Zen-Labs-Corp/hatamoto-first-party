package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

type portalRig struct {
	*pageRig
	stripe   *stripeFake
	customer string // what portalCustomerSQL answers
}

func newPortalRig(t *testing.T, signedIn, stripe bool) *portalRig {
	t.Helper()
	r := &portalRig{pageRig: newPageRig(t, signedIn), customer: `{"stripe_customer":"cus_test_1","membership":true}`}
	if stripe {
		r.withStripeSettings()
	}
	r.stripe = useStripe(t)
	r.stripe.answers["POST https://api.stripe.com/v1/billing_portal/sessions"] = [2]string{"200", `{"url":"https://billing.stripe.com/p/session/test_1"}`}
	inner := r.answer
	r.answer = func(c call) (string, error) {
		if c.sql == portalCustomerSQL {
			return r.customer, nil
		}
		return inner(c)
	}
	return r
}

func (r *portalRig) get(t *testing.T) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Pattern: "/portal", Headers: map[string]string{}, Cookies: r.cookies})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPortalNoSession303(t *testing.T) {
	r := newPortalRig(t, false, true)
	res := r.get(t)
	want := "/signin?" + url.Values{"next": {"/account"}}.Encode()
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != want {
		t.Errorf("%d %q", res.Status, res.Headers["Location"])
	}
	if len(r.stripe.calls) != 0 {
		t.Error("a Stripe call without a session")
	}
}

func TestPortalUnconfigured(t *testing.T) {
	r := newPortalRig(t, true, false)
	res := r.get(t)
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "Online billing is not set up. Please contact us.") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
	if len(r.stripe.calls) != 0 || len(r.logs) != 0 {
		t.Errorf("%d fetches, logs %v", len(r.stripe.calls), r.logs)
	}
}

func TestPortalNoCustomer(t *testing.T) {
	for _, row := range []string{`{"stripe_customer":null,"membership":true}`, `{"stripe_customer":"cus_test_1","membership":false}`, `null`, `{"stripe_customer":"bad/id","membership":true}`} {
		r := newPortalRig(t, true, true)
		r.customer = row
		res := r.get(t)
		if res.Status != http.StatusOK || !strings.Contains(res.Body, "There is no online membership to manage.") || len(r.stripe.calls) != 0 {
			t.Errorf("%s: %d %s, %d fetches", row, res.Status, res.Body, len(r.stripe.calls))
		}
	}
}

func TestPortalPage(t *testing.T) {
	r := newPortalRig(t, true, true)
	res := r.get(t)
	if res.Status != http.StatusOK || !strings.Contains(res.Body, `href="https://billing.stripe.com/p/session/test_1"`) || res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("%d %s %v", res.Status, res.Body, res.Headers)
	}
	if loc := res.Headers["Location"]; loc != "" {
		t.Errorf("a Location header %q", loc)
	}
	f := r.stripe.calls[0].form()
	if f.Get("customer") != "cus_test_1" || f.Get("return_url") != testOrigin+"/account" || r.stripe.calls[0].timeoutMS > 8000 {
		t.Errorf("form %v timeout %d", f, r.stripe.calls[0].timeoutMS)
	}
	for _, bad := range []string{"https://checkout.stripe.com/c/pay/x", "http://billing.stripe.com/p/x", "https://evil.example.test/p/x", "https://billing.stripe.com:444/p/x", ""} {
		r := newPortalRig(t, true, true)
		r.stripe.answers["POST https://api.stripe.com/v1/billing_portal/sessions"] = [2]string{"200", `{"url":"` + bad + `"}`}
		res := r.get(t)
		if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "stripe.com") || !strings.Contains(res.Body, "Billing could not be opened.") {
			t.Errorf("%q: %d %s", bad, res.Status, res.Body)
		}
	}
}

func TestPortalStripeDown(t *testing.T) {
	r := newPortalRig(t, true, true)
	r.stripe.answers["POST https://api.stripe.com/v1/billing_portal/sessions"] = [2]string{"400", `{"error":{"message":"No configuration ` + testStripeKey + ` a@example.test"}}`}
	res := r.get(t)
	if res.Status != http.StatusServiceUnavailable || !strings.Contains(res.Body, "Billing could not be opened. Please try again in a moment.") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if strings.Contains(res.Body, testStripeKey) || strings.Contains(res.Body, "configuration") {
		t.Error("Stripe's text in the page")
	}
	if len(r.logs) != 1 || strings.Contains(r.logs[0], testStripeKey) || strings.Contains(r.logs[0], "example.test") {
		t.Errorf("logs %v", r.logs)
	}
	r.stripe.netErr = errors.New("network down")
	if res := r.get(t); res.Status != http.StatusServiceUnavailable {
		t.Errorf("network error: %d", res.Status)
	}
}
