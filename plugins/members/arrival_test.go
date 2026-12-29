package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestArrivalLabel(t *testing.T) {
	cases := []struct {
		name, raw, want string
		ok              bool
	}{
		{"search host", `{"f":{"h":"google.com"}}`, "search", true},
		{"search host with www", `{"f":{"h":"www.google.com"}}`, "search", true},
		{"search host, other suffix", `{"f":{"h":"google.co.uk"}}`, "search", true},
		{"search name on a foreign domain", `{"f":{"h":"google.evil.com"}}`, "shared", true},
		{"webmail before search", `{"f":{"h":"mail.google.com"}}`, "newsletter", true},
		{"medium email", `{"f":{"m":"email"}}`, "newsletter", true},
		{"medium beats host", `{"f":{"h":"t.co","m":"newsletter"}}`, "newsletter", true},
		{"social host", `{"f":{"h":"t.co"}}`, "social", true},
		{"medium social", `{"f":{"m":"social"}}`, "social", true},
		{"medium organic", `{"f":{"m":"organic"}}`, "search", true},
		{"paid flag", `{"f":{"h":"google.com","g":true}}`, "other", true},
		{"medium cpc", `{"f":{"m":"cpc"}}`, "other", true},
		{"own host", `{"f":{"h":"example.com"}}`, "direct", true},
		{"own host with www and port", `{"f":{"h":"www.example.com:8080"}}`, "direct", true},
		{"empty touch", `{"f":{}}`, "direct", true},
		{"source only", `{"f":{"s":"partner"}}`, "shared", true},
		{"other host", `{"f":{"h":"blog.example.net"}}`, "shared", true},
		{"last when first is null", `{"f":null,"l":{"h":"bing.com"}}`, "search", true},
		{"first wins", `{"f":{"h":"bing.com"},"l":{"h":"t.co"}}`, "search", true},
		{"both null", `{"f":null,"l":null}`, "", false},
		{"empty object", `{}`, "", false},
		{"empty", ``, "", false},
		{"oversize", `{"f":{"s":"` + strings.Repeat("a", 1025) + `"}}`, "", false},
		{"array", `[1]`, "", false},
		{"trailing data", `{"f":{}} x`, "", false},
		{"touch is a string", `{"f":"x"}`, "", false},
		{"not json", `google.com`, "", false},
		{"odd characters", `{"f":{"h":"Exa mple<>.net"}}`, "shared", true},
		{"unknown key", `{"f":{"h":"bing.com","z":1},"x":2}`, "search", true},
	}
	for _, c := range cases {
		got, ok := arrivalLabel(c.raw, "example.com")
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got (%q, %v), want (%q, %v)", c.name, got, ok, c.want, c.ok)
		}
	}
	// Exactly at the cap is accepted.
	pad := `{"f":{"h":"bing.com"}}`
	pad += strings.Repeat(" ", maxArrivalRaw-len(pad))
	if got, ok := arrivalLabel(pad, ""); !ok || got != "search" {
		t.Errorf("1024 bytes: (%q, %v)", got, ok)
	}
}

func TestSignupArrivalLabel(t *testing.T) {
	cases := []struct {
		name   string
		attr   string
		cookie map[string]string
		want   string
	}{
		{"hm_attr search", `{"f":{"h":"bing.com"}}`, nil, "search"},
		{"own host", `{"f":{"h":"site.example.com"}}`, nil, "direct"},
		{"hm_attr wins over the cookie", `{"f":{"h":"bing.com"}}`, map[string]string{"ref": "social"}, "search"},
		{"invalid falls back to the cookie", `{"f":`, map[string]string{"ref": "social"}, "social"},
		{"oversize falls back", `{"f":{"s":"` + strings.Repeat("a", 1100) + `"}}`, map[string]string{"ref": "shared"}, "shared"},
		{"neither", "", nil, "other"},
		{"invalid and no cookie", `[]`, nil, "other"},
	}
	for _, c := range cases {
		h, m := site(t)
		form := url.Values{"email": {"ada@example.com"}}
		if c.attr != "" {
			form.Set("hm_attr", c.attr)
		}
		req := formReq("/signup", form, c.cookie)
		req.Headers["origin"] = "https://site.example.com"
		res := do(req)
		if len(m.events) == 0 || m.events[0].Kind != "signup" || m.events[0].Ref != c.want {
			t.Errorf("%s: events %+v, want ref %q", c.name, m.events, c.want)
		}
		for _, l := range h.logs {
			if strings.Contains(l, "hm_attr") || strings.Contains(l, "bing") {
				t.Errorf("%s: log holds the attribution: %q", c.name, l)
			}
		}
		assertNoSecrets(t, h.logs)
		for _, ck := range res.SetCookies {
			if ck.Name == "ref" {
				t.Errorf("%s: the signup set the ref cookie", c.name)
			}
		}
		if res.Status != 303 {
			t.Errorf("%s: status %d", c.name, res.Status)
		}
	}
}

func TestSelfHostOf(t *testing.T) {
	for _, c := range []struct {
		headers map[string]string
		want    string
	}{
		{map[string]string{"origin": "https://www.example.com"}, "example.com"},
		{map[string]string{"referer": "https://example.com:8443/p/x"}, "example.com"},
		{map[string]string{"origin": "https://a.example.com", "referer": "https://b.example.com/"}, "a.example.com"},
		{map[string]string{"origin": "null"}, ""},
		{nil, ""},
	} {
		if got := selfHostOf(sdk.HTTPRequest{Headers: c.headers}); got != c.want {
			t.Errorf("%v: %q, want %q", c.headers, got, c.want)
		}
	}
}
