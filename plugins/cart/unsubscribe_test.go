package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const unsubToken = "0123456789abcdef0123456789abcdef"

func unsubRequest(t *testing.T, r sdk.HTTPRequest) sdk.HTTPResponse {
	t.Helper()
	r.Method, r.Pattern, r.Path = "POST", routeUnsubscribe, routeUnsubscribe
	in, _ := json.Marshal(r)
	out, err := guest.Handle(guest.HTTPExport, in)
	if err != nil {
		t.Fatal(err)
	}
	var res sdk.HTTPResponse
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestUnsubscribeRouteReadsTheTokenFromTheQueryThenTheBody(t *testing.T) {
	form := map[string]string{"content-type": "application/x-www-form-urlencoded"}
	for name, r := range map[string]sdk.HTTPRequest{
		"query":        {Query: map[string][]string{"t": {unsubToken}}},
		"one click":    {Query: map[string][]string{"t": {unsubToken}}, Headers: form, Body: "List-Unsubscribe=One-Click"},
		"body":         {Headers: form, Body: "t=" + unsubToken},
		"query wins":   {Query: map[string][]string{"t": {unsubToken}}, Headers: form, Body: "t=ffffffffffffffffffffffffffffffff"},
		"no header":    {Query: map[string][]string{"t": {unsubToken}}, Headers: map[string]string{}},
		"same site":    {Query: map[string][]string{"t": {unsubToken}}, Headers: map[string]string{"sec-fetch-site": "same-origin"}},
		"cookies only": {Query: map[string][]string{"t": {unsubToken}}, Cookies: map[string]string{"cart": liveID}},
	} {
		h := newFakeHost(t)
		res := unsubRequest(t, r)
		args := h.execArgs(sqlUnsubscribe)
		if res.Status != 200 || res.Headers["Content-Type"] != "text/plain" || len(res.SetCookies) != 0 || res.Body != unsubscribedText {
			t.Errorf("%s: answer = %+v", name, res)
		}
		if len(args) != 1 || args[0][0] != tokenHash(unsubToken) {
			t.Errorf("%s: statements = %v", name, args)
		}
	}
}

// Every token, known or not, malformed or missing, gets the same answer.
func TestUnsubscribeAnswerIsTheSameForEveryToken(t *testing.T) {
	newFakeHost(t)
	want := unsubRequest(t, sdk.HTTPRequest{Query: map[string][]string{"t": {unsubToken}}})
	for _, q := range []map[string][]string{nil, {"t": {""}}, {"t": {"zz"}}, {"t": {"ffffffffffffffffffffffffffffffff"}}, {"x": {"1"}}} {
		h := newFakeHost(t)
		got := unsubRequest(t, sdk.HTTPRequest{Query: q})
		if got.Status != want.Status || got.Body != want.Body || len(got.SetCookies) != 0 || len(got.Headers) != len(want.Headers) {
			t.Errorf("query %v: %+v, want %+v", q, got, want)
		}
		if len(h.execArgs(sqlUnsubscribe)) > 1 {
			t.Errorf("query %v ran %d statements", q, len(h.execArgs(sqlUnsubscribe)))
		}
	}
}

func TestUnsubscribeRefusesCrossSiteAndFailsLoud(t *testing.T) {
	h := newFakeHost(t)
	res := unsubRequest(t, sdk.HTTPRequest{Query: map[string][]string{"t": {unsubToken}}, Headers: map[string]string{"sec-fetch-site": "cross-site"}})
	if res.Status != 403 || len(h.calls) != 0 || len(res.SetCookies) != 0 {
		t.Errorf("cross-site = %+v, %d calls", res, len(h.calls))
	}
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "sam@example.test"}
	}
	res = unsubRequest(t, sdk.HTTPRequest{Query: map[string][]string{"t": {unsubToken}}})
	if res.Status != 503 || strings.Contains(strings.Join(h.logs, " "), "@") || strings.Contains(strings.Join(h.logs, " "), unsubToken) {
		t.Errorf("failure = %+v, logs %v", res, h.logs)
	}
}

func TestUnsubscribePageShowsAFormAndWritesNothing(t *testing.T) {
	h := newFakeHost(t)
	out := runFilter(t, sdk.PageContext{Path: pathUnsubscribe, Query: map[string]string{"t": unsubToken}})
	if len(out.Blocks) != 1 || out.Blocks[0].Type != "cart_notice" || len(h.calls) != 0 || len(out.SetCookies) != 0 {
		t.Fatalf("blocks %+v, %d calls, cookies %v", out.Blocks, len(h.calls), out.SetCookies)
	}
	html := renderSection(t, "cart_notice", out.Blocks[0].Content)
	for _, want := range []string{`method="post"`, `action="/p/cart/remind/unsubscribe"`, `name="t" value="` + unsubToken + `"`, "Unsubscribe"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	for _, q := range []map[string]string{nil, {"t": "zz"}, {"t": strings.ToUpper(unsubToken)}} {
		out = runFilter(t, sdk.PageContext{Path: pathUnsubscribe, Query: q})
		if html := renderSection(t, "cart_notice", out.Blocks[0].Content); strings.Contains(html, "<form") {
			t.Errorf("query %v shows a form", q)
		}
	}
}
