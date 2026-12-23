package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func alertPost(t *testing.T, kv ...string) sdk.HTTPResponse {
	t.Helper()
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return send(t, post{pattern: routeAlert, body: v.Encode()})
}

func wantAlertAnswer(t *testing.T, res sdk.HTTPResponse, path, code string) {
	t.Helper()
	c, _ := cookieNamed(res, cookieMsg)
	if res.Status != 303 || res.Headers["Location"] != path || c.Value != code {
		t.Errorf("answer = %d %q msg %q, want 303 %q msg %q", res.Status, res.Headers["Location"], c.Value, path, code)
	}
	if _, ok := cookieNamed(res, cookieCart); ok {
		t.Error("the alert set a cart cookie")
	}
}

const towelPath = "/products/waffle-tea-towel"

func TestAlertStoresOnlyForASoldOutVariant(t *testing.T) {
	for name, tc := range map[string]struct {
		stock, variant string
		stored         bool
	}{
		"sold out":      {`{"moss":0,"sand":5}`, "moss", true},
		"in stock":      {`{"moss":5,"sand":5}`, "moss", false},
		"other variant": {`{"moss":0,"sand":5}`, "sand", false},
		"unknown key":   {`{"moss":0,"sand":5}`, "nope", false},
		"no key":        {`{"moss":0,"sand":5}`, "", false},
		"untracked":     {`{"moss":-1,"sand":5}`, "moss", false},
	} {
		h := newRouteHost(t, routeProduct)
		h.stock = tc.stock
		res := alertPost(t, "entry", "p1", "variant", tc.variant, "email", "Sam@Example.test ")
		wantAlertAnswer(t, res, towelPath, "alertok")
		args := h.execArgs(sqlAlertSignup)
		if tc.stored != (len(args) == 1) {
			t.Errorf("%s: stored = %v, want %v", name, len(args) == 1, tc.stored)
			continue
		}
		if tc.stored {
			a := args[0]
			if a[0] != "p1" || a[1] != "moss" || a[2] != "Sam@Example.test" || a[3] != emailHash("sam@example.test") || a[5] != maxAlertPending {
				t.Errorf("%s: args = %v", name, a)
			}
		}
	}
	assertGuardWords(t, sqlAlertSignup)
}

func TestAlertProductWithoutVariantsAndBackorder(t *testing.T) {
	plain := `{"id":"p1","schema_slug":"product","slug":"mug","name":"Mug","status":"published","path":"/products/mug","attributes":{"price":8}}`
	h := newRouteHost(t, plain)
	h.stock = `{"":0}`
	wantAlertAnswer(t, alertPost(t, "entry", "p1", "email", "sam@example.test"), "/products/mug", "alertok")
	if len(h.execArgs(sqlAlertSignup)) != 1 {
		t.Error("a sold out product stored no alert")
	}
	wantAlertAnswer(t, alertPost(t, "entry", "p1", "variant", "moss", "email", "sam@example.test"), "/products/mug", "alertok")
	if len(h.execArgs(sqlAlertSignup)) != 1 {
		t.Error("a variant the product does not have stored an alert")
	}
	cont := `{"id":"p1","schema_slug":"product","slug":"mug","name":"Mug","status":"published","path":"/products/mug","attributes":{"price":8,"variants":[{"key":"a","label":"A","oversell":"continue"},{"key":"b","label":"B"}]}}`
	h = newRouteHost(t, cont)
	h.stock = `{"a":0,"b":0}`
	h.variants = func(call) (string, error) {
		return `[{"key":"a","option1":"A","oversell":"continue"},{"key":"b","option1":"B"}]`, nil
	}
	alertPost(t, "entry", "p1", "variant", "a", "email", "sam@example.test")
	if len(h.execArgs(sqlAlertSignup)) != 0 {
		t.Error("a back-order variant stored an alert")
	}
}

func TestAlertAnswersTheSameForEveryCase(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.stock = `{"moss":0,"sand":5}`
	want := alertPost(t, "entry", "p1", "variant", "moss", "email", "sam@example.test")
	for name, kv := range map[string][]string{
		"repeat":          {"entry", "p1", "variant", "moss", "email", "sam@example.test"},
		"other case":      {"entry", "p1", "variant", "moss", "email", "SAM@example.test"},
		"in stock":        {"entry", "p1", "variant", "sand", "email", "sam@example.test"},
		"bad variant":     {"entry", "p1", "variant", "zz", "email", "sam@example.test"},
		"another address": {"entry", "p1", "variant", "moss", "email", "kim@example.test"},
	} {
		got := alertPost(t, kv...)
		if got.Status != want.Status || got.Headers["Location"] != want.Headers["Location"] || len(got.SetCookies) != len(want.SetCookies) || got.SetCookies[0].Value != want.SetCookies[0].Value {
			t.Errorf("%s: %+v differs from %+v", name, got, want)
		}
	}
}

func TestAlertRefusalsAndFailures(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.stock = `{"moss":0,"sand":5}`
	for _, bad := range []string{"", "nope", "a b@example.test", "a@", strings.Repeat("a", 250) + "@example.test"} {
		wantAlertAnswer(t, alertPost(t, "entry", "p1", "variant", "moss", "email", bad), towelPath, "email")
	}
	if len(h.execArgs(sqlAlertSignup)) != 0 {
		t.Error("a malformed address stored an alert")
	}
	// An unknown product has no page to go back to.
	h.entities = func(map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrNotFound} }
	wantAlertAnswer(t, alertPost(t, "entry", "p1", "variant", "moss", "email", "sam@example.test"), pathShop, "alertok")
	wantAlertAnswer(t, alertPost(t, "entry", "../x", "email", "sam@example.test"), pathShop, "alertok")
	// A cross-site post is refused before any host call.
	h = newRouteHost(t, routeProduct)
	res := send(t, post{pattern: routeAlert, body: "entry=p1&email=sam%40example.test", headers: map[string]string{
		"content-type": "application/x-www-form-urlencoded", "sec-fetch-site": "cross-site"}})
	if res.Status != 403 || len(h.calls) != 0 {
		t.Errorf("cross-site = %d, %d calls", res.Status, len(h.calls))
	}
	// A database failure is told, and logs no address.
	h = newRouteHost(t, routeProduct)
	h.stock = `{"moss":0,"sand":5}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlAlertSignup {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "sam@example.test"}
		}
		return inner(c)
	}
	wantAlertAnswer(t, alertPost(t, "entry", "p1", "variant", "moss", "email", "sam@example.test"), towelPath, "error")
	if strings.Contains(strings.Join(h.logs, " "), "@") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestAlertContent(t *testing.T) {
	set := settings{Currency: "GBP", NewStock: "sold_out", LowStock: 3}
	p := optionFixture(t, []option{{Name: "Colour", Values: []string{"Sand", "Ink"}}, {Name: "Size", Values: []string{"S", "M"}}})
	if a := alertContent(p, map[string]int{"v1": 2, "v2": 1, "v3": 5, "v4": 1}, set); a != nil {
		t.Errorf("alert with everything in stock: %v", a)
	}
	if a := alertContent(p, map[string]int{"v1": 2, "v2": 0, "v3": 5, "v4": 1}, set); a["variant"] != "v2" || a["choices"] != nil {
		t.Errorf("one sold out variant: %v", a)
	}
	a := alertContent(p, map[string]int{"v1": 2, "v2": 0, "v3": 0, "v4": 1}, set)
	choices, _ := a["choices"].([]map[string]any)
	if len(choices) != 2 || choices[0]["key"] != "v2" || choices[0]["label"] != "Sand / M" {
		t.Errorf("two sold out variants: %v", a)
	}
}

func TestSectionBuyAlertGolden(t *testing.T) {
	basic := `{"price":20,"option_label":"Colour","variants":[{"key":"moss","label":"Moss","price":14},{"key":"sand","label":"Sand","price":7.5},{"key":"ink","label":"Ink","price":9}]}`
	html := renderSection(t, "cart_buy", buyFixture(t, basic, map[string]int{"moss": 5, "sand": 0, "ink": 0}, 0))
	for _, want := range []string{`<form class="cart-alert" method="post" action="/p/cart/alert">`, `name="entry" value="p1"`, `<select name="variant"><option value="sand">Sand</option><option value="ink">Ink</option></select>`, `type="email" name="email"`, "Notify me"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	golden(t, "cart_buy_alert", html)
	one := renderSection(t, "cart_buy", buyFixture(t, basic, map[string]int{"moss": 5, "sand": 0, "ink": 2}, 0))
	if !strings.Contains(one, `<input type="hidden" name="variant" value="sand">`) || strings.Contains(one, "<select") {
		t.Errorf("one sold out variant should be a hidden field:\n%s", one)
	}
	if none := renderSection(t, "cart_buy", buyFixture(t, basic, map[string]int{"moss": 5, "sand": 1, "ink": 2}, 0)); strings.Contains(none, "cart-alert") {
		t.Error("an alert form with everything in stock")
	}
}

func TestAlertAtTheGlobalCapIsNotTheThanks(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.stock = `{"moss":0,"sand":5}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlAlertFull {
			return "true", nil
		}
		return inner(c)
	}
	wantAlertAnswer(t, alertPost(t, "entry", "p1", "variant", "moss", "email", "sam@example.test"), towelPath, "error")
	if len(h.execArgs(sqlAlertSignup)) != 0 {
		t.Error("an alert was stored at the cap")
	}
}
