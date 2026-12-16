package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func formReq(body string, headers map[string]string) sdk.HTTPRequest {
	h := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	for k, v := range headers {
		h[k] = v
	}
	return sdk.HTTPRequest{Method: "POST", Pattern: "/checkout", Headers: h, Body: body}
}

func TestParseForm(t *testing.T) {
	const site = "https://example.org"
	cases := []struct {
		name string
		req  sdk.HTTPRequest
		want int
	}{
		{"good", formReq("a=1", nil), 0},
		{"good with charset", formReq("a=1", map[string]string{"content-type": "application/x-www-form-urlencoded; charset=utf-8"}), 0},
		{"same origin", formReq("a=1", map[string]string{"Origin": site}), 0},
		{"json", formReq("a=1", map[string]string{"Content-Type": "application/json", "content-type": "application/json"}), 415},
		{"no content type", sdk.HTTPRequest{Body: "a=1"}, 415},
		{"base64", func() sdk.HTTPRequest { r := formReq("", nil); r.BodyB64 = "YT0x"; return r }(), 400},
		{"bad escape", formReq("a=%zz", nil), 400},
		{"too big", formReq("a="+strings.Repeat("x", 16<<10), nil), 413},
		{"other origin", formReq("a=1", map[string]string{"Origin": "https://evil.example"}), 403},
		{"null origin", formReq("a=1", map[string]string{"Origin": "null"}), 403},
	}
	for _, c := range cases {
		if _, code := parseForm(c.req, site); code != c.want {
			t.Errorf("%s: code %d, want %d", c.name, code, c.want)
		}
	}
	// With an unknown site origin no Origin header can be proven the site's.
	if _, code := parseForm(formReq("a=1", map[string]string{"Origin": site}), ""); code != 403 {
		t.Errorf("origin with unknown site: %d", code)
	}
	v, _ := parseForm(formReq("a=%20x%20&b=1", nil), site)
	if formValue(v, "a") != "x" || formValue(url.Values{"k": {strings.Repeat("é", 600)}}, "k") != strings.Repeat("é", 500) {
		t.Error("formValue does not trim and cap")
	}
}

func TestSee303(t *testing.T) {
	r := see303("/donate", url.Values{"session_id": {"cs_1"}})
	if r.Status != http.StatusSeeOther || r.Headers["Location"] != "/donate?session_id=cs_1" {
		t.Errorf("see303 = %+v", r)
	}
	for _, bad := range []string{"https://evil.example", "//evil.example", "donate", "/a?b", "/a\r\nX: y"} {
		if r := see303(bad, nil); r.Status != http.StatusInternalServerError {
			t.Errorf("see303(%q) = %d", bad, r.Status)
		}
	}
}

func TestSeeOffsite(t *testing.T) {
	good := "https://checkout.stripe.com/c/pay/cs_test_a1#fid=x"
	r, ok := seeOffsite(good, checkoutHosts)
	if !ok || r.Status != http.StatusSeeOther || r.Headers["Location"] != good || r.Headers["Cache-Control"] != "no-store" {
		t.Errorf("seeOffsite = %+v %v", r, ok)
	}
	for _, bad := range []string{
		"https://billing.stripe.com/p/x", "https://evil.example/x", "http://checkout.stripe.com/x",
		"https://checkout.stripe.com:443/x", "https://u@checkout.stripe.com/x", "https://Checkout.stripe.com/x",
		"https://checkout.stripe.com./x", "https://checkout.stripe.com/x y", "https://checkout.stripe.com/x\tz",
		"https://checkout.stripe.com\\@evil.example/", "//checkout.stripe.com/x", "/donate", "",
	} {
		if r, ok := seeOffsite(bad, checkoutHosts); ok || r.Status != 0 {
			t.Errorf("seeOffsite(%q) = %+v %v", bad, r, ok)
		}
	}
}

func TestSiteOrigin(t *testing.T) {
	h := newFakeHost(t)
	if got := siteOrigin(); got != "" {
		t.Errorf("host down: %q", got)
	}
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["path"] != "/donate" {
			t.Errorf("asked for %v", a["path"])
		}
		return `{"url":"https://example.org/donate"}`, nil
	}
	if got := siteOrigin(); got != "https://example.org" {
		t.Errorf("siteOrigin = %q", got)
	}
	for in, want := range map[string]string{"ftp://x/y": "", "": "", "/donate": "", "http://localhost:8080/a": "http://localhost:8080"} {
		if got := originOf(in); got != want {
			t.Errorf("originOf(%q) = %q, want %q", in, got, want)
		}
	}
}
