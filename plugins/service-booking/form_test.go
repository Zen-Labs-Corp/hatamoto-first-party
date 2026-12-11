package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const testOrigin = "https://salon.example.test"

func formReq(body string, h map[string]string) sdk.HTTPRequest {
	hd := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	for k, v := range h {
		hd[k] = v
	}
	return sdk.HTTPRequest{Method: http.MethodPost, Body: body, Headers: hd}
}

func TestParseForm(t *testing.T) {
	v, code := parseForm(formReq("a=1&b=x+y", map[string]string{"origin": testOrigin}), testOrigin)
	if code != 0 || v.Get("a") != "1" || v.Get("b") != "x y" {
		t.Fatalf("valid post = %v, %d", v, code)
	}
	if _, code := parseForm(formReq("a=1", nil), testOrigin); code != 0 {
		t.Errorf("no Origin header = %d, want 0", code)
	}
	cases := []struct {
		name string
		req  sdk.HTTPRequest
		want int
	}{
		{"json", formReq("a=1", map[string]string{"Content-Type": "application/json"}), http.StatusUnsupportedMediaType},
		{"no type", sdk.HTTPRequest{Body: "a=1"}, http.StatusUnsupportedMediaType},
		{"base64", func() sdk.HTTPRequest { r := formReq("", nil); r.BodyB64 = "YT0x"; return r }(), http.StatusBadRequest},
		{"too big", formReq("a="+strings.Repeat("x", maxFormBody), nil), http.StatusRequestEntityTooLarge},
		{"foreign origin", formReq("a=1", map[string]string{"Origin": "https://evil.example.test"}), http.StatusForbidden},
		{"origin unknown", formReq("a=1", map[string]string{"Origin": testOrigin}), http.StatusForbidden},
		{"bad escape", formReq("a=%zz", nil), http.StatusBadRequest},
	}
	for _, c := range cases {
		origin := testOrigin
		if c.name == "origin unknown" {
			origin = ""
		}
		if _, got := parseForm(c.req, origin); got != c.want {
			t.Errorf("%s = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestFormValueAndSee303(t *testing.T) {
	v := url.Values{"a": {"  " + strings.Repeat("é", 600) + "  "}}
	if got := []rune(formValue(v, "a")); len(got) != maxFormValue {
		t.Errorf("formValue has %d runes, want %d", len(got), maxFormValue)
	}
	r := see303("/appointments", url.Values{"step": {"taken"}})
	if r.Status != http.StatusSeeOther || r.Headers["Location"] != "/appointments?step=taken" {
		t.Errorf("see303 = %d %q", r.Status, r.Headers["Location"])
	}
	for _, bad := range []string{"//evil.example.test", "https://x", "/a?b", "/a\r\nX: y", `/a\b`} {
		if got := see303(bad, nil); got.Status != http.StatusInternalServerError {
			t.Errorf("see303(%q) = %d, want 500", bad, got.Status)
		}
	}
}

func TestServePublicDispatch(t *testing.T) {
	newFakeHost(t)
	for _, p := range []struct{ method, pattern string }{
		{http.MethodPost, routeHold}, {http.MethodPost, routeDetails}, {http.MethodPost, routeConfirm},
		{http.MethodPost, routeMove}, {http.MethodPost, routeCancel}, {http.MethodGet, routeICS},
	} {
		if _, ok := servePublic(sdk.HTTPRequest{Method: p.method, Pattern: p.pattern}); !ok {
			t.Errorf("%s %s is not routed", p.method, p.pattern)
		}
	}
	for _, p := range []struct{ method, pattern string }{
		{http.MethodGet, routeHold}, {http.MethodPost, routeICS}, {http.MethodGet, "/admin/staff"}, {http.MethodPost, "/other"},
	} {
		if _, ok := servePublic(sdk.HTTPRequest{Method: p.method, Pattern: p.pattern}); ok {
			t.Errorf("%s %s is routed by servePublic", p.method, p.pattern)
		}
	}
}

func TestSiteOrigin(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"url":"https://salon.example.test/appointments"}`, nil
	}
	if got := siteOrigin(); got != testOrigin {
		t.Errorf("siteOrigin = %q", got)
	}
	h.entities = func(string, map[string]any) (string, error) { return `{"url":""}`, nil }
	if got := siteOrigin(); got != "" {
		t.Errorf("empty url gave %q", got)
	}
	h.entities = nil
	if got := siteOrigin(); got != "" {
		t.Errorf("host error gave %q", got)
	}
	for _, bad := range []string{"javascript:alert(1)", "ftp://x.example.test", "/relative", "http://"} {
		if originOf(bad) != "" {
			t.Errorf("originOf(%q) is not empty", bad)
		}
	}
}
