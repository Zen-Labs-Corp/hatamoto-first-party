package main

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func formPost(body, contentType string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Body: body, Headers: map[string]string{"content-type": contentType}}
}

func TestFormBody(t *testing.T) {
	const form = "application/x-www-form-urlencoded"
	v, ok := formBody(formPost("t=abc&op=update", "application/x-www-form-urlencoded; charset=UTF-8"))
	if !ok || v.Get("t") != "abc" || v.Get("op") != "update" {
		t.Fatalf("formBody = %v, %v", v, ok)
	}
	b64 := formPost("", form)
	b64.BodyB64 = "dD1hYmM="
	for name, r := range map[string]sdk.HTTPRequest{
		"base64":    b64,
		"too long":  formPost("a="+strings.Repeat("x", maxFormBytes), form),
		"json":      formPost(`{"t":"abc"}`, "application/json"),
		"no type":   {Method: "POST", Body: "t=abc"},
		"bad query": formPost("a=%zz", form),
	} {
		if _, ok := formBody(r); ok {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, ok := formBody(formPost("a="+strings.Repeat("x", maxFormBytes-2), form)); !ok {
		t.Error("a body at the cap was refused")
	}
}

func TestQuoteHrefAndBack(t *testing.T) {
	if got := quoteHref("a b&c", "", 0); got != "/quote?t=a+b%26c" {
		t.Errorf("href = %q", got)
	}
	got := quoteHref("tok", "pay", 2)
	u, err := url.Parse(got)
	if err != nil || u.Path != "/quote" || u.Query().Get("t") != "tok" || u.Query().Get("s") != "pay" || u.Query().Get("v") != "2" {
		t.Errorf("href = %q, %v", got, err)
	}
	r := backToQuote("tok", "paid")
	if r.Status != 303 || r.Headers["Location"] != "/quote?s=paid&t=tok" || r.Headers["Cache-Control"] != "no-store" || r.Body != "" {
		t.Errorf("back = %+v", r)
	}
	if loc := backToQuote("//evil.example/", "").Headers["Location"]; !strings.HasPrefix(loc, "/quote?") {
		t.Errorf("location = %q", loc)
	}
	for _, s := range []string{"accept", "pay", "superseded", "closed"} {
		if !pageStates[s] {
			t.Errorf("state %q unknown", s)
		}
	}
	if len(pageStates) != 13 || pageStates["x"] || pageStates[""] {
		t.Errorf("pageStates = %v", pageStates)
	}
}

func TestPastValidUntil(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		at, zone, until string
		past            bool
	}{
		{"2027-01-07T23:30:00Z", "Europe/London", "2027-01-07", false},
		{"2027-01-08T00:00:00Z", "Europe/London", "2027-01-07", true},
		{"2027-01-07T23:30:00Z", "UTC", "2027-01-07", false},
		{"2027-01-08T00:00:00Z", "UTC", "2027-01-07", true},
		{"2027-01-07T23:30:00Z", "Asia/Tokyo", "2027-01-07", true},
		{"2027-01-08T00:00:00Z", "No/Such_Zone", "2027-01-07", true},
		{"2030-01-01T00:00:00Z", "UTC", "", false},
	} {
		if got := pastValidUntil(c.until, at(c.at), c.zone); got != c.past {
			t.Errorf("pastValidUntil(%q, %s, %s) = %v, want %v", c.until, c.at, c.zone, got, c.past)
		}
	}
	if got := siteDateAt(at("2027-07-01T23:30:00Z"), "Europe/London"); got != "2027-07-02" {
		t.Errorf("summer date = %q", got)
	}
}

func TestFakeHostFetch(t *testing.T) {
	h := newFakeHost(t)
	var out struct{ Status int }
	if err := callHost(sdk.FnHTTPFetch, map[string]any{"url": "https://x"}, &out); err == nil {
		t.Error("a nil fetch must fail")
	}
	h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":"{}"}`, nil }
	if err := callHost(sdk.FnHTTPFetch, map[string]any{"url": "https://x"}, &out); err != nil || out.Status != 200 {
		t.Errorf("fetch = %+v, %v", out, err)
	}
	if len(h.fetches) != 2 || h.otherCalls(sdk.FnHTTPFetch) != 2 {
		t.Errorf("recorded %d fetches", len(h.fetches))
	}
}
