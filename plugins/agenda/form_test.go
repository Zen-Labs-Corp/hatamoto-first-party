package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// fakeCell answers a db.query with one cell, given as JSON.
func fakeCell(out any, cell string) error {
	return jsonInto(`{"rows":[[`+cell+`]]}`, out)
}

func formReq(body string, h map[string]string) sdk.HTTPRequest {
	if h == nil {
		h = map[string]string{}
	}
	if _, ok := h["content-type"]; !ok {
		h["content-type"] = "application/x-www-form-urlencoded; charset=utf-8"
	}
	return sdk.HTTPRequest{Method: "POST", Body: body, Headers: h}
}

func TestParseForm(t *testing.T) {
	const site = "https://example.org"
	for _, c := range []struct {
		name   string
		r      sdk.HTTPRequest
		origin string
		want   int
	}{
		{"ok", formReq("a=1&b=2", nil), site, 0},
		{"matching origin", formReq("a=1", map[string]string{"Origin": site}), site, 0},
		{"other origin", formReq("a=1", map[string]string{"origin": "https://evil.example"}), site, 403},
		{"origin with unknown site", formReq("a=1", map[string]string{"origin": "https://evil.example"}), "", 0},
		{"json", formReq("{}", map[string]string{"content-type": "application/json"}), site, 415},
		{"no content type", sdk.HTTPRequest{Body: "a=1"}, site, 415},
		{"base64", func() sdk.HTTPRequest { r := formReq("", nil); r.BodyB64 = "AAAA"; return r }(), site, 400},
		{"too big", formReq("a="+strings.Repeat("x", maxFormBody), nil), site, 413},
		{"bad escape", formReq("a=%zz", nil), site, 400},
	} {
		v, status := parseForm(c.r, c.origin)
		if status != c.want {
			t.Errorf("%s: status = %d, want %d", c.name, status, c.want)
		}
		if c.want == 0 && v.Get("a") != "1" {
			t.Errorf("%s: a = %q", c.name, v.Get("a"))
		}
	}
}

func TestSee303(t *testing.T) {
	res := see303("/call-for-proposals", url.Values{"cfp": {"sent"}})
	if res.Status != 303 || res.Headers["Location"] != "/call-for-proposals?cfp=sent" || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("see303 = %+v", res)
	}
	for _, bad := range []string{"//x.example", "x", "/a?b", "/a\r\nSet-Cookie: x", `/\x`} {
		res := see303(bad, nil)
		if res.Status != http.StatusInternalServerError || res.Headers["Location"] != "" || res.Headers["Cache-Control"] != "no-store" {
			t.Errorf("see303(%q) = %+v", bad, res)
		}
	}
	res = back("/cfp-edit", "saved", url.Values{"token": {"abc"}})
	if loc := res.Headers["Location"]; loc != "/cfp-edit?cfp=saved&token=abc" {
		t.Errorf("back = %q", loc)
	}
}

func TestFormErrorNoStore(t *testing.T) {
	res := formError(403)
	if res.Status != 403 || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("formError = %+v", res)
	}
}

func TestSiteOrigin(t *testing.T) {
	s := defaultSettings()
	s.SiteURL = "https://fallback.example.org/x"
	var asked string
	host := func(url string, err error) {
		callHost = func(fn string, args, out any) error {
			if fn != "entities.get" {
				t.Fatalf("unexpected host call %q", fn)
			}
			asked = args.(map[string]any)["path"].(string)
			if err != nil {
				return err
			}
			return jsonInto(`{"url":"`+url+`"}`, out)
		}
	}
	host("https://example.org/call-for-proposals", nil)
	if got := siteOrigin(s); got != "https://example.org" || asked != "/call-for-proposals" {
		t.Errorf("origin = %q (asked %q)", got, asked)
	}
	host("", nil)
	if got := siteOrigin(s); got != "https://fallback.example.org" {
		t.Errorf("fallback = %q", got)
	}
	host("", errors.New("down"))
	if got := siteOrigin(s); got != "https://fallback.example.org" {
		t.Errorf("host error fallback = %q", got)
	}
	s.SiteURL = ""
	if got := siteOrigin(s); got != "" {
		t.Errorf("unknown = %q", got)
	}
	host("javascript:alert(1)", nil)
	if got := siteOrigin(s); got != "" {
		t.Errorf("bad scheme = %q", got)
	}
}

func jsonInto(doc string, out any) error { return json.Unmarshal([]byte(doc), out) }
