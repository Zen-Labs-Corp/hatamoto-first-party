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

// TestParseFormLimit checks the body cap is the one given, and parseForm keeps 4 KiB.
func TestParseFormLimit(t *testing.T) {
	body := "a=" + strings.Repeat("x", 6<<10)
	if _, got := parseFormLimit(formReq(body, nil), 8<<10); got != 0 {
		t.Errorf("6 KiB under an 8 KiB cap: status %d", got)
	}
	if _, got := parseFormLimit(formReq(body, nil), 4<<10); got != 413 {
		t.Errorf("6 KiB under a 4 KiB cap: status %d", got)
	}
	if _, got := parseForm(formReq(body, nil)); got != 413 {
		t.Errorf("parseForm 6 KiB: status %d", got)
	}
}

// TestCleanText checks whitespace, control and invisible characters and the rune cap.
func TestCleanText(t *testing.T) {
	cases := []struct {
		in   string
		max  int
		want string
		ok   bool
	}{
		{"  hello  ", 500, "hello", true},
		{"a\r\nb\u200b", 500, "a  b", true},
		{"a\x00b\x07c\u202e", 500, "abc", true},
		{strings.Repeat("a", 501), 500, strings.Repeat("a", 501), false},
		{strings.Repeat("é", 500), 500, strings.Repeat("é", 500), true},
		{"", 500, "", true},
	}
	for _, c := range cases {
		got, ok := cleanText(c.in, c.max)
		if got != c.want || ok != c.ok {
			t.Errorf("cleanText(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// TestSee303At checks the fragment is kept only in the anchor shape.
func TestSee303At(t *testing.T) {
	if res := see303At("/g/x", nil, "f-ok_1"); res.Headers["Location"] != "/g/x#f-ok_1" {
		t.Errorf("good fragment: %q", res.Headers["Location"])
	}
	for _, frag := range []string{"bad#x", "a b", strings.Repeat("a", 300)} {
		if res := see303At("/g/x", nil, frag); res.Status != 303 || strings.Contains(res.Headers["Location"], "#") {
			t.Errorf("%.10q: %d %q", frag, res.Status, res.Headers["Location"])
		}
	}
	if res := see303At("/g/x#y", nil, "f-a"); res.Status != 500 {
		t.Errorf("path with #: %d", res.Status)
	}
}
