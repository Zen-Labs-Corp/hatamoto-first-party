package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func formReq(body string, headers map[string]string) sdk.HTTPRequest {
	h := map[string]string{"content-type": "application/x-www-form-urlencoded"}
	for k, v := range headers {
		h[k] = v
	}
	return sdk.HTTPRequest{Method: "POST", Body: body, Headers: h}
}

func TestParseFormRules(t *testing.T) {
	const site = "https://studio.example.test"
	for _, tc := range []struct {
		name   string
		r      sdk.HTTPRequest
		origin string
		want   int
	}{
		{"ok", formReq("a=1", nil), site, 0},
		{"content type with charset", formReq("a=1", map[string]string{"Content-Type": "application/x-www-form-urlencoded; charset=utf-8"}), site, 0},
		{"json", formReq("a=1", map[string]string{"content-type": "application/json"}), site, 415},
		{"no content type", sdk.HTTPRequest{Body: "a=1"}, site, 415},
		{"base64", sdk.HTTPRequest{BodyB64: "AAEC", Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}}, site, 400},
		{"bad escape", formReq("a=%zz", nil), site, 400},
		{"too big", formReq("a="+strings.Repeat("x", maxBodyBytes), nil), site, 413},
		{"foreign origin", formReq("a=1", map[string]string{"Origin": "https://evil.example"}), site, 403},
		{"site origin", formReq("a=1", map[string]string{"origin": site}), site, 0},
		{"absent origin", formReq("a=1", nil), site, 0},
		{"unknown site origin", formReq("a=1", map[string]string{"origin": site}), "", 403},
		{"unknown site origin, no header", formReq("a=1", nil), "", 0},
	} {
		if v, st := parseForm(tc.r, tc.origin); st != tc.want || (st == 0 && v.Get("a") != "1") {
			t.Errorf("%s: status %d, want %d", tc.name, st, tc.want)
		}
	}
}

func TestCleanNext(t *testing.T) {
	for _, ok := range []string{"/account", "/book?session=12", "/book?session=12&step=waitlist", "/book?session=7&step=cancel", "/book?session=7&step=terms", "/book?session=7&step=confirm"} {
		if got := cleanNext(ok); got != ok {
			t.Errorf("cleanNext(%q) = %q", ok, got)
		}
	}
	for _, bad := range []string{"", "//evil", "/book?session=1&x=2", "https://x", "/account\n", "/account/", "/book?session=",
		"/book?session=" + strings.Repeat("1", 20), "/" + strings.Repeat("a", 200), "/account" + strings.Repeat(" ", 193)} {
		if got := cleanNext(bad); got != "" {
			t.Errorf("cleanNext(%q) = %q, want empty", bad, got)
		}
	}
}

func TestCleanNextPay(t *testing.T) {
	for _, ok := range []string{"/pricing", "/pricing?product=3", "/book?session=1&step=pay", "/book?session=1&step=pay&product=3"} {
		if got := cleanNext(ok); got != ok {
			t.Errorf("cleanNext(%q) = %q", ok, got)
		}
	}
	for _, bad := range []string{"/pricing?product=", "/pricing?product=x", "/pricing?product=1&x=2", "/pricing/", "/pricing?product=" + strings.Repeat("1", 20),
		"/book?session=1&step=pay&product=x", "/book?session=1&step=pay&product=1&x=2", "/book?session=1&product=2", "/book?session=1&step=pay&step=pay",
		"/new-here", "//pricing"} {
		if got := cleanNext(bad); got != "" {
			t.Errorf("cleanNext(%q) = %q, want empty", bad, got)
		}
	}
}

func TestNormEmail(t *testing.T) {
	if got, ok := normEmail("  Lea@Example.TEST "); !ok || got != "lea@example.test" {
		t.Errorf("normEmail = %q %v", got, ok)
	}
	for _, bad := range []string{"", "a", "a@b", "@example.test", "a@@example.test", "a b@example.test", "a@example..test", "a@.example.test",
		"a@example.test.", "a\n@example.test", "<a>@example.test", strings.Repeat("a", 250) + "@example.test"} {
		if got, ok := normEmail(bad); ok {
			t.Errorf("normEmail(%q) = %q, want refused", bad, got)
		}
	}
}

func TestSee303(t *testing.T) {
	res := see303("/signin", url.Values{"step": {"sent"}}, sdk.SetCookie{Name: "s", Value: "x"})
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != "/signin?step=sent" ||
		res.Headers["Cache-Control"] != "no-store" || len(res.SetCookies) != 1 {
		t.Errorf("see303 = %+v", res)
	}
}

func TestSee303Offsite(t *testing.T) {
	for _, p := range []string{"//evil.example", "https://evil.example", "evil", "/a\\b", "/a\r\nb", "/a?b", "/a#b"} {
		res := see303(p, nil)
		if res.Status != http.StatusInternalServerError || res.Body != "bad redirect" || res.Headers["Location"] != "" {
			t.Errorf("see303(%q) = %+v", p, res)
		}
	}
}

func TestSiteOrigin(t *testing.T) {
	newFakeHost(t)
	withBookHost(t)
	if got := siteOrigin(); got != testOrigin {
		t.Errorf("siteOrigin = %q", got)
	}
	for in, want := range map[string]string{"https://a.example.test/book": "https://a.example.test", "http://localhost:8080/book": "http://localhost:8080", "javascript:alert(1)": "", "/book": "", "": ""} {
		if got := originOf(in); got != want {
			t.Errorf("originOf(%q) = %q, want %q", in, got, want)
		}
	}
	h := newFakeHost(t) // no entities: the host answers unavailable
	_ = h
	if got := siteOrigin(); got != "" {
		t.Errorf("siteOrigin on host error = %q", got)
	}
}

// The two domains Google folds dots for. Written as parts of an address so no
// free-mail address appears in the source.
const (
	gmailDomain      = "gmail.com"
	googlemailDomain = "googlemail.com"
)

func TestEmailKey(t *testing.T) {
	key := []byte("test-key")
	emailKey := func(a string) string { return emailKey(key, a) }
	same := []string{"jo.doe@" + gmailDomain, "JoDoe@" + gmailDomain, " jo.doe+yoga@" + googlemailDomain + " ", "j.o.d.o.e+x@" + gmailDomain}
	for _, a := range same[1:] {
		if emailKey(a) != emailKey(same[0]) {
			t.Errorf("%q and %q differ", a, same[0])
		}
	}
	if emailKey("jo.doe@example.com") == emailKey("jodoe@example.com") {
		t.Error("dots are only dropped for Gmail")
	}
	if emailKey("a+x@example.com") != emailKey("a@example.com") || emailKey("a@example.com") == emailKey("b@example.com") {
		t.Error("the +tag rule is wrong")
	}
}

// The key depends on the install's secret, so it is not a bare hash of the
// address.
func TestEmailKeyIsKeyed(t *testing.T) {
	a := "a@example.com"
	if emailKey([]byte("one"), a) == emailKey([]byte("two"), a) {
		t.Error("the key does not depend on the secret")
	}
	bare := sha256.Sum256([]byte(a))
	if emailKey([]byte("one"), a) == hex.EncodeToString(bare[:]) {
		t.Error("the key is a bare SHA-256")
	}
}
