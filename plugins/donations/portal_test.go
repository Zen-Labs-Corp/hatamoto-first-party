package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const portalURL = "POST https://api.stripe.com/v1/billing_portal/sessions"

// portalEnv is the checkout fake host with a session for donor 3 that owns
// gift 4 (customer cus_1); any other pair has no running gift.
func portalEnv(t *testing.T) (*fakeHost, *stripeFake, string) {
	t.Helper()
	h, f := checkoutEnv(t, "")
	h.answer = func(c call) (string, error) {
		if c.sql != portalSubSQL {
			t.Errorf("unexpected SQL %.50q", c.sql)
		}
		if argI(c.args[0]) == 4 && argI(c.args[1]) == 3 {
			return `{"customer":"cus_1"}`, nil
		}
		return "", errNoRows
	}
	f.answers[portalURL] = [2]string{"200", `{"url":"https://billing.stripe.com/p/session/x"}`}
	return h, f, manageToken(t, h, "sess")
}

func portalReq(t, s string) sdk.HTTPRequest {
	q := map[string][]string{}
	if t != "" {
		q["t"] = []string{t}
	}
	if s != "" {
		q["s"] = []string{s}
	}
	return sdk.HTTPRequest{Method: "GET", Pattern: "/manage/portal", Query: q}
}

func TestManagePortalLink(t *testing.T) {
	_, f, tok := portalEnv(t)
	res := serveManagePortal(portalReq(tok, "4"))
	if res.Status != 303 || res.Headers["Location"] != "https://billing.stripe.com/p/session/x" || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("%d %v %s", res.Status, res.Headers, res.Body)
	}
	if len(f.calls) != 1 || f.calls[0].method != "POST" || f.calls[0].url != "https://api.stripe.com/v1/billing_portal/sessions" {
		t.Fatalf("calls %+v", f.calls)
	}
	v := f.calls[0].form()
	if strings.Contains(f.calls[0].body, tok) {
		t.Error("the session token went to Stripe")
	}
	if v.Get("customer") != "cus_1" || v.Get("return_url") != testSite+"/donate/manage" {
		t.Errorf("form %v", v)
	}
}

func TestManagePortalRoute(t *testing.T) {
	_, _, tok := portalEnv(t)
	r := portalReq(tok, "4")
	res, err := serve(r)
	if err != nil || res.Status != 303 {
		t.Fatalf("%v %d", err, res.Status)
	}
}

func TestManagePortalRefusesOtherAddresses(t *testing.T) {
	for _, u := range []string{"https://evil.example/x", "http://billing.stripe.com/x", "https://billing.stripe.com:444/x", "https://u@billing.stripe.com/x", "https://checkout.stripe.com/x", "https://billing.stripe.com/x y", ""} {
		_, f, tok := portalEnv(t)
		f.answers[portalURL] = [2]string{"200", `{"url":"` + u + `"}`}
		res := serveManagePortal(portalReq(tok, "4"))
		if res.Status != 503 || res.Headers["Location"] != "" || (u != "" && strings.Contains(res.Body, u)) || strings.Contains(res.Body, "href=\"http") {
			t.Errorf("%q: %d %s", u, res.Status, res.Body)
		}
	}
}

func TestManagePortalStripeError(t *testing.T) {
	h, f, tok := portalEnv(t)
	f.answers[portalURL] = [2]string{"500", `{"error":{"message":"sk_test_leak"}}`}
	res := serveManagePortal(portalReq(tok, "4"))
	if res.Status != 503 || strings.Contains(res.Body, "sk_test_leak") || strings.Contains(res.Body, "href=\"https") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "sk_test_leak") {
			t.Errorf("log %q", l)
		}
	}
}

func TestManagePortalExpired(t *testing.T) {
	_, f, tok := portalEnv(t)
	unknown, _ := newToken()
	for name, r := range map[string]sdk.HTTPRequest{
		"unknown token": portalReq(unknown, "4"),
		"other gift":    portalReq(tok, "5"),
		"no gift":       portalReq(tok, ""),
		"bad gift":      portalReq(tok, "x"),
		"bad token":     portalReq("short", "4"),
		"no token":      portalReq("", "4"),
	} {
		res := serveManagePortal(r)
		if res.Status != 410 || !strings.Contains(res.Body, "expired") || !strings.Contains(res.Body, `href="`+pathManage+`"`) {
			t.Errorf("%s: %d %s", name, res.Status, res.Body)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("Stripe was called: %+v", f.calls)
	}
}

func TestCheckoutURLHosts(t *testing.T) {
	if !checkoutURLOK("https://checkout.stripe.com/c/pay/x") || checkoutURLOK("https://billing.stripe.com/x") {
		t.Error("checkout hosts")
	}
	if !portalURLOK("https://billing.stripe.com/p/session/x") || portalURLOK("https://checkout.stripe.com/x") {
		t.Error("portal hosts")
	}
}
