package main

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var regexpCode = regexp.MustCompile(`: (\d{6})\n`)

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func claimEntry(attrs map[string]any) *entryRef {
	return &entryRef{ID: "p1", SchemaSlug: defaultSlug, Name: "Entry One", Status: "published", Attributes: attrs}
}

func TestClaimTarget(t *testing.T) {
	c := &contributor{ID: 1, Email: "jo@shop.example.org"}
	refusedExtra := settings{ClaimRefused: []string{"example.net"}}
	cases := []struct {
		name   string
		s      settings
		attrs  map[string]any
		c      *contributor
		method string
		to     string
		msg    string
	}{
		{"listed valid", settings{}, map[string]any{"public_email": "hello@shop.example.org"}, c, "listed", "hello@shop.example.org", ""},
		{"listed at an owner-refused domain", refusedExtra, map[string]any{"public_email": "hello@example.net"}, c, "listed", "", "no_listed"},
		{"listed at a refused subdomain", refusedExtra, map[string]any{"public_email": "hello@mail.example.net"}, c, "listed", "", "no_listed"},
		{"listed at a shipped free-mail host", settings{}, map[string]any{"public_email": "hello@" + refusedDomains[0]}, c, "listed", "", "no_listed"},
		{"listed missing", settings{}, map[string]any{}, c, "listed", "", "no_listed"},
		{"listed not an address", settings{}, map[string]any{"public_email": "call us"}, c, "listed", "", "no_listed"},
		{"domain same site", settings{}, map[string]any{"website": "https://www.shop.example.org/about"}, c, "domain", "jo@shop.example.org", ""},
		{"domain subdomain address", settings{}, map[string]any{"website": "shop.example.org"}, &contributor{Email: "jo@mail.shop.example.org"}, "domain", "jo@mail.shop.example.org", ""},
		{"domain other site", settings{}, map[string]any{"website": "https://other.example.com"}, c, "domain", "", "no_domain"},
		{"domain same last two labels only", settings{}, map[string]any{"website": "https://shop.example.co.uk"}, &contributor{Email: "jo@other.co.uk"}, "domain", "", "no_domain"},
		{"domain under a public suffix", settings{}, map[string]any{"website": "https://shop.example.co.uk"}, &contributor{Email: "jo@mail.example.co.uk"}, "domain", "jo@mail.example.co.uk", ""},
		{"domain no website", settings{}, map[string]any{}, c, "domain", "", "no_domain"},
		{"domain website on a builder host", settings{}, map[string]any{"website": "https://shop.wixsite.com"}, &contributor{Email: "jo@shop.wixsite.com"}, "domain", "", "no_domain"},
		{"domain refused by the owner", refusedExtra, map[string]any{"website": "https://example.net"}, &contributor{Email: "jo@example.net"}, "domain", "", "no_domain"},
		{"manual needs no address", settings{}, map[string]any{}, c, "manual", "", ""},
	}
	for _, tc := range cases {
		to, msg := claimTarget(tc.s, claimEntry(tc.attrs), tc.c, tc.method)
		if to != tc.to || msg != tc.msg {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", tc.name, to, msg, tc.to, tc.msg)
		}
	}
}

// claimUnitHost answers a live session, a published entry and a claim row.
func claimUnitHost(t *testing.T, attrs map[string]any) (*fakeHost, *alertMail, []byte) {
	h, mm, key := signinHost(t)
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["path"] == "/account" {
			return `{"id":"p0","url":"https://shop.example/account"}`, nil
		}
		if args["id"] != "p1" {
			return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
		}
		return `{"id":"p1","schema_slug":"listing","name":"Entry One","status":"published","attributes":` + mustJSON(attrs) + `}`, nil
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "lst_sessions"):
			return `{"id":7,"email":"jo@shop.example.org"}`, nil
		case strings.Contains(c.sql, "INSERT INTO lst_claims"):
			return `{"id":5,"locked":false}`, nil
		}
		return "null", nil
	}
	return h, mm, key
}

func claimForm(t *testing.T, key []byte, entry string, extra url.Values) url.Values {
	t.Helper()
	b := signBack(key, back{P: "/account", E: entry})
	v := url.Values{"b": {b}, "c": {csrfFor(key, tokenHash(testSID))}}
	for k, e := range extra {
		v[k] = e
	}
	return v
}

func TestClaimIgnoresAnAddressInTheForm(t *testing.T) {
	_, mm, key := claimUnitHost(t, map[string]any{"public_email": "hello@shop.example.org"})
	f := claimForm(t, key, "p1", url.Values{"method": {"listed"}, "to": {"x@example.org"}, "email": {"y@example.org"}, "public_email": {"z@example.org"}})
	r := serveClaim(contributorFormReq("/c/claim", f, map[string]string{"sid": testSID}))
	if _, v := viewOf(t, key, location(t, r)); v.K != "claim" || v.M != "code_sent" || v.E != "p1" || v.L != "5" {
		t.Errorf("view %+v", v)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "hello@shop.example.org" {
		t.Fatalf("mail %+v", mm.sent)
	}
}

func TestClaimCodeIsNeverLoggedOrRedirected(t *testing.T) {
	h, mm, key := claimUnitHost(t, map[string]any{"public_email": "hello@shop.example.org"})
	f := claimForm(t, key, "p1", url.Values{"method": {"listed"}})
	r := serveClaim(contributorFormReq("/c/claim", f, map[string]string{"sid": testSID}))
	m := regexpCode.FindStringSubmatch(mm.sent[0].Text)
	if m == nil {
		t.Fatalf("no code in %q", mm.sent[0].Text)
	}
	if strings.Contains(r.Headers["Location"], m[1]) {
		t.Error("the redirect holds the code")
	}
	for _, c := range h.dbCalls() {
		for _, a := range c.args {
			if a == m[1] {
				t.Error("the raw code reached the database")
			}
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, m[1]) || strings.Contains(l, "example.org") {
			t.Errorf("log holds a secret: %q", l)
		}
	}
}

func TestClaimRefusals(t *testing.T) {
	_, mm, key := claimUnitHost(t, map[string]any{"public_email": "hello@" + refusedDomains[0], "website": "https://other.example.com"})
	cookies := map[string]string{"sid": testSID}
	for name, tc := range map[string]struct {
		entry string
		extra url.Values
		want  string
	}{
		"listed refused":   {"p1", url.Values{"method": {"listed"}}, "no_listed"},
		"domain mismatch":  {"p1", url.Values{"method": {"domain"}}, "no_domain"},
		"manual no note":   {"p1", url.Values{"method": {"manual"}, "note": {"  \n "}}, "note_needed"},
		"unknown entry":    {"nope", url.Values{"method": {"listed"}}, "gone"},
		"no entry in back": {"", url.Values{"method": {"listed"}}, "gone"},
	} {
		r := serveClaim(contributorFormReq("/c/claim", claimForm(t, key, tc.entry, tc.extra), cookies))
		if _, v := viewOf(t, key, location(t, r)); v.M != tc.want {
			t.Errorf("%s: %+v, want %s", name, v, tc.want)
		}
	}
	if r := serveClaim(contributorFormReq("/c/claim", claimForm(t, key, "p1", url.Values{"method": {"sms"}}), cookies)); r.Status != 400 {
		t.Errorf("unknown method: status %d", r.Status)
	}
	if len(mm.sent) != 0 {
		t.Errorf("mail sent on refusals: %+v", mm.sent)
	}
}
