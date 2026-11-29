package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func formReq(body string, h map[string]string) sdk.HTTPRequest {
	hdr := map[string]string{"content-type": "application/x-www-form-urlencoded"}
	for k, v := range h {
		hdr[k] = v
	}
	return sdk.HTTPRequest{Method: "POST", Body: body, Headers: hdr}
}

func TestFormPostRules(t *testing.T) {
	const origin = "https://hotel.example"
	cases := []struct {
		name string
		r    sdk.HTTPRequest
		want int
	}{
		{"plain", formReq("a=1", nil), 0},
		{"charset param", formReq("a=1", map[string]string{"Content-Type": "application/x-www-form-urlencoded; charset=UTF-8"}), 0},
		{"json", formReq("a=1", map[string]string{"content-type": "application/json"}), 415},
		{"multipart", formReq("a=1", map[string]string{"content-type": "multipart/form-data; boundary=x"}), 415},
		{"no content type", sdk.HTTPRequest{Body: "a=1"}, 415},
		{"16 KiB", formReq("a="+strings.Repeat("x", 16<<10-2), nil), 0},
		{"16 KiB + 1", formReq("a="+strings.Repeat("x", 16<<10-1), nil), 413},
		{"base64", sdk.HTTPRequest{BodyB64: "AAEC", Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}}, 400},
		{"bad escape", formReq("a=%zz", nil), 400},
		{"origin ok", formReq("a=1", map[string]string{"origin": origin}), 0},
		{"origin absent", formReq("a=1", nil), 0},
		{"origin other", formReq("a=1", map[string]string{"Origin": "https://evil.example"}), 403},
		{"origin null", formReq("a=1", map[string]string{"origin": "null"}), 403},
	}
	for _, c := range cases {
		if _, got := parseForm(c.r, origin); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}
	// With an unknown site origin no Origin header can be shown to be the
	// site's; a post without one still passes.
	if _, got := parseForm(formReq("a=1", map[string]string{"origin": "https://x.example"}), ""); got != 403 {
		t.Errorf("unknown site origin with a header: %d", got)
	}
	if _, got := parseForm(formReq("a=1", nil), ""); got != 0 {
		t.Errorf("unknown site origin without a header: %d", got)
	}
	v, _ := parseForm(formReq("a=1&a=2&b=%20x%20", nil), origin)
	if v.Get("a") != "1" || formValue(v, "b") != "x" {
		t.Errorf("values = %v", v)
	}
}

func TestFormValueCap(t *testing.T) {
	v := url.Values{"m": {strings.Repeat("é", 600)}}
	if n := len([]rune(formValue(v, "m"))); n != 500 {
		t.Errorf("runes = %d", n)
	}
}

func TestSee303SameSiteOnly(t *testing.T) {
	r := see303("/book/details", url.Values{"t": {"x y"}})
	if r.Status != http.StatusSeeOther || r.Headers["Location"] != "/book/details?t=x+y" {
		t.Errorf("redirect = %+v", r)
	}
	if r := see303("/book", nil); r.Headers["Location"] != "/book" {
		t.Errorf("no query: %+v", r)
	}
	for _, bad := range []string{"//evil.example", "https://evil.example/", "book", "/a\r\nSet-Cookie: x", "/a?b=1", "/\\evil.example", ""} {
		if r := see303(bad, nil); r.Status == http.StatusSeeOther || r.Headers["Location"] != "" {
			t.Errorf("%q redirected: %+v", bad, r)
		}
	}
}
