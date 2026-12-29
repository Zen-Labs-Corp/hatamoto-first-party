package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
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

// TestSigninPerAddressLimit: with the host's address key, one visitor address
// gets the setting's number of requests an hour; past it the answer is the same
// 303 and no mail goes out, for a known and an unknown address alike. Without a
// key there is no per-address limit.
func TestSigninPerAddressLimit(t *testing.T) {
	h, m := site(t)
	h.settings = `{"signin_per_address_hour":3}`
	counts := map[string]int{}
	h.db[sqlCounterBump] = func(a []any) (string, int64, error) {
		counts[argStr(a, 0)]++
		return strconv.Itoa(counts[argStr(a, 0)]), 0, nil
	}
	for i, e := range []string{"a", "b", "c"} {
		addMember(m, int64(i+1), "active", t0, t0)
		m.member(int64(i + 1)).Email = e + "@example.com"
	}
	send := func(key, email string) sdk.HTTPResponse {
		req := formReq("/signin", url.Values{"email": {email}}, nil)
		req.AddrKey = key
		return do(req)
	}
	var answers []string
	for _, email := range []string{"a@example.com", "b@example.com", "c@example.com", "a@example.com", "nobody@example.com"} {
		res := send("visitor-1", email)
		answers = append(answers, strconv.Itoa(res.Status)+" "+res.Headers["Location"])
		if res.Status != 303 {
			t.Fatalf("%s: %d", email, res.Status)
		}
	}
	if len(h.mails) != 3 {
		t.Errorf("%d mails, want 3 (the fourth request of one address is past the limit)", len(h.mails))
	}
	// A refused request answers like a sent one: same status and target.
	if answers[3][:3] != answers[0][:3] {
		t.Errorf("answers differ: %v", answers)
	}
	// Another address is counted on its own.
	if res := send("visitor-2", "b@example.com"); res.Status != 303 || len(h.mails) != 4 {
		t.Errorf("other visitor: %d, %d mails", res.Status, len(h.mails))
	}
	for k := range counts {
		if strings.Contains(k, "visitor-") {
			t.Errorf("counter key %q holds the host key", k)
		}
	}
	// No key from the host: no per-address limit.
	before := len(counts)
	for range 5 {
		send("", "c@example.com")
	}
	if got := counts; len(got) > before+1 {
		t.Errorf("keyless requests made counters: %v", got)
	}
	// The setting at 0 turns the limit off.
	h.settings = `{"signin_per_address_hour":0}`
	n := len(h.mails)
	for range 5 {
		send("visitor-3", "a@example.com")
	}
	if len(h.mails) == n {
		t.Error("limit 0 still refused everything")
	}
}

// TestSigninPerNetworkLimit: an IPv6 client that changes its address inside its
// /64 gets a new AddrKey each time but keeps its NetKey, so the network is
// limited at four times the setting. Without a NetKey only the address counts.
func TestSigninPerNetworkLimit(t *testing.T) {
	h, m := site(t)
	h.settings = `{"signin_per_address_hour":2}`
	counts := map[string]int{}
	h.db[sqlCounterBump] = func(a []any) (string, int64, error) {
		counts[argStr(a, 0)]++
		return strconv.Itoa(counts[argStr(a, 0)]), 0, nil
	}
	for i := range 20 {
		addMember(m, int64(i+1), "active", t0, t0)
		m.member(int64(i + 1)).Email = "u" + strconv.Itoa(i) + "@example.com"
	}
	next := 0
	send := func(addr, net string) {
		next++
		req := formReq("/signin", url.Values{"email": {"u" + strconv.Itoa(next) + "@example.com"}}, nil)
		req.AddrKey, req.NetKey = addr, net
		if res := do(req); res.Status != 303 {
			t.Fatalf("%d", res.Status)
		}
	}
	// Ten requests from ten addresses of one network: eight are within 4x2.
	for i := range 10 {
		send("addr-"+strconv.Itoa(i), "net-1")
	}
	if len(h.mails) != 8 {
		t.Errorf("%d mails, want 8", len(h.mails))
	}
	for k := range counts {
		if strings.Contains(k, "net-") || strings.Contains(k, "addr-") {
			t.Errorf("counter key %q holds a host key", k)
		}
	}
	// Another network starts at zero.
	n := len(h.mails)
	send("addr-x", "net-2")
	if len(h.mails) != n+1 {
		t.Error("other network refused")
	}
	// No NetKey: only the address counts, as before.
	h.mails = nil
	for range 3 {
		send("addr-y", "")
	}
	if len(h.mails) != 2 {
		t.Errorf("%d mails without a net key, want 2", len(h.mails))
	}
}

// TestSignupCrossOrigin: a sign-up post from another site is refused before it
// creates a member or sends a mail; the same site, no Origin and null pass.
func TestSignupCrossOrigin(t *testing.T) {
	signup := func(origin string) (*fakeHost, *model, int) {
		h, m := site(t)
		req := formReq("/signup", url.Values{"email": {"new@example.com"}}, nil)
		if origin != "" {
			req.Headers["origin"] = origin
		}
		return h, m, do(req).Status
	}
	h, m, status := signup("https://evil.example")
	if status != 403 || len(h.mails) != 0 || len(m.members) != 0 {
		t.Fatalf("foreign: %d, %d mails, %d members", status, len(h.mails), len(m.members))
	}
	for _, origin := range []string{"https://site.example.com", "", "null"} {
		if _, m, status := signup(origin); status != 303 || m.byEmail("new@example.com") == nil {
			t.Errorf("origin %q: %d", origin, status)
		}
	}
}
