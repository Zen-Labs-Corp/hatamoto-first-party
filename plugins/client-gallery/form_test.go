package main

import (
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

// TestFormPostRules checks content type, size and encoding rules of parseForm.
func TestFormPostRules(t *testing.T) {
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
		{"4 KiB", formReq("a="+strings.Repeat("x", 4<<10-2), nil), 0},
		{"4 KiB + 1", formReq("a="+strings.Repeat("x", 4<<10-1), nil), 413},
		{"base64", sdk.HTTPRequest{BodyB64: "AAEC", Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}}, 400},
		{"bad escape", formReq("a=%zz", nil), 400},
		{"any origin", formReq("a=1", map[string]string{"origin": "https://other.example"}), 0},
	}
	for _, c := range cases {
		if _, got := parseForm(c.r); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}
}

// TestFormValueTrimsAndCaps checks formValue trims and cuts at 254 runes.
func TestFormValueTrimsAndCaps(t *testing.T) {
	v := url.Values{"a": {"  hi  "}, "b": {strings.Repeat("é", 300)}}
	if got := formValue(v, "a"); got != "hi" {
		t.Errorf("a = %q", got)
	}
	if got := []rune(formValue(v, "b")); len(got) != 254 {
		t.Errorf("b has %d runes", len(got))
	}
	if formValue(v, "missing") != "" {
		t.Error("missing key not empty")
	}
}

// TestSee303 checks the redirect keeps to same-site paths.
func TestSee303(t *testing.T) {
	res := see303("/g/abc1234567", url.Values{"view": {"wrong"}})
	if res.Status != 303 || res.Headers["Location"] != "/g/abc1234567?view=wrong" || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("redirect = %+v", res)
	}
	if res := see303("/galleries", nil); res.Headers["Location"] != "/galleries" {
		t.Errorf("no query: %+v", res)
	}
	for _, p := range []string{"//x", "http://x", "x", "/a\\b", "/a\r\nb", "/a?b=1"} {
		if res := see303(p, nil); res.Status != 500 || res.Headers["Location"] != "" {
			t.Errorf("%q not refused: %+v", p, res)
		}
	}
}
