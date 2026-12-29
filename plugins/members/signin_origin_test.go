package main

import (
	"net/url"
	"testing"
)

func TestSigninCrossOrigin(t *testing.T) {
	signin := func(origin string) (*fakeHost, *model, int) {
		h, m := site(t)
		req := formReq("/signin", url.Values{"email": {"new@example.com"}, "join": {"1"}}, nil)
		if origin != "" {
			req.Headers["origin"] = origin
		}
		return h, m, do(req).Status
	}

	h, m, status := signin("https://evil.example")
	if status != 403 || len(h.mails) != 0 || len(m.members) != 0 {
		t.Fatalf("foreign: %d, %d mails, %d members", status, len(h.mails), len(m.members))
	}
	for _, origin := range []string{"https://site.example.com.evil.example", "https://site.example.com:8443"} {
		if _, _, status := signin(origin); status != 403 {
			t.Errorf("origin %q: %d, want 403", origin, status)
		}
	}
	for _, origin := range []string{"https://site.example.com", "", "null", "https://site.example.com:443", "http://site.example.com", "HTTPS://Site.Example.COM"} {
		h, m, status := signin(origin)
		if status != 303 || len(h.mails) != 1 || m.byEmail("new@example.com") == nil {
			t.Errorf("origin %q: %d, %d mails", origin, status, len(h.mails))
		}
	}
}

func TestSigninOriginIDN(t *testing.T) {
	cases := map[string]string{
		"bücher.example":      "xn--bcher-kva.example",
		"münchen.de":          "xn--mnchen-3ya.de",
		"例え.jp":               "xn--r8jz45g.jp",
		"Site.Example.COM":    "site.example.com",
		"shop.bücher.example": "shop.xn--bcher-kva.example",
	}
	for in, want := range cases {
		if got := asciiHost(in); got != want {
			t.Errorf("asciiHost(%q) = %q, want %q", in, got, want)
		}
	}
	h, m := site(t)
	h.entities[0]["url"] = "https://bücher.example/signin"
	for _, origin := range []string{"https://xn--bcher-kva.example", "https://bücher.example", "https://BÜCHER.example"} {
		req := formReq("/signin", url.Values{"email": {"new@example.com"}, "join": {"1"}}, nil)
		req.Headers["origin"] = origin
		if status := do(req).Status; status != 303 {
			t.Errorf("origin %q: %d, want 303", origin, status)
		}
	}
	req := formReq("/signin", url.Values{"email": {"new2@example.com"}, "join": {"1"}}, nil)
	req.Headers["origin"] = "https://xn--evil-kva.example"
	if status := do(req).Status; status != 403 || m.byEmail("new2@example.com") != nil {
		t.Errorf("foreign punycode: %d", status)
	}
}
