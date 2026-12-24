package main

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	springCode = `{"id":3,"code":"SPRING10","title":"10% off","type":"percent","scope":"order","value":1000,"scope_ids":[],"min_spend":0,"min_qty":0,"starts_at":null,"ends_at":null,"max_uses":0,"uses":0,"once_per_email":false,"active":true}`
	bigSpend   = `{"id":4,"code":"BIGSPEND","title":"","type":"percent","scope":"order","value":1000,"scope_ids":[],"min_spend":100000,"min_qty":0,"starts_at":null,"ends_at":null,"max_uses":0,"uses":0,"once_per_email":false,"active":true}`
)

// discountRouteHost serves a live cart with two lines and the given discount
// rows (the live ones; the store filters dates and uses in SQL).
func discountRouteHost(t *testing.T, rows string) *routeHost {
	h := cartHost(t, twoLines, "")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlLiveDiscounts {
			return "[" + rows + "]", nil
		}
		return inner(c)
	}
	return h
}

func codeStored(h *routeHost) (string, bool) {
	for _, c := range h.execs() {
		if c.sql == sqlSetCartCode {
			return c.args[1].(string), true
		}
	}
	return "", false
}

func TestDiscountRouteApplyAndRemove(t *testing.T) {
	h := discountRouteHost(t, springCode)
	res := send(t, post{pattern: routeDiscount, body: form("code", " spring10 ")})
	wantSee(t, res, "/cart?code=applied", "")
	if code, ok := codeStored(h); !ok || code != "spring10" {
		t.Errorf("stored code = %q (%v), want the trimmed input", code, ok)
	}

	h = discountRouteHost(t, springCode)
	res = send(t, post{pattern: routeDiscount, body: form("remove", "1")})
	wantSee(t, res, "/cart?code=removed", "")
	if code, ok := codeStored(h); !ok || code != "" {
		t.Errorf("remove stored %q (%v), want an empty code", code, ok)
	}
}

// ISC-A-3: unknown, expired, used-up and ineligible codes get one answer, and
// nothing is stored for them.
func TestDiscountRouteRefusalsAreIdentical(t *testing.T) {
	cases := map[string]struct{ rows, code string }{
		"unknown":      {"", "NOPE"},
		"expired":      {"", "SPRING10"}, // the store reads live rows only
		"used up":      {"", "SPRING10"},
		"minimum":      {bigSpend, "BIGSPEND"},
		"empty code":   {springCode, "  "},
		"members only": {strings.Replace(springCode, `"active":true`, `"active":true,"access_level":"members","access_tiers":[]`, 1), "SPRING10"},
	}
	var first sdk.HTTPResponse
	for name, c := range cases {
		h := discountRouteHost(t, c.rows)
		res := send(t, post{pattern: routeDiscount, body: form("code", c.code)})
		wantSee(t, res, "/cart?code=refused", "")
		if len(res.SetCookies) != 0 {
			t.Errorf("%s: cookies = %+v", name, res.SetCookies)
		}
		if _, stored := codeStored(h); stored {
			t.Errorf("%s: a refused code was stored", name)
		}
		if first.Status == 0 {
			first = res
		} else if !reflect.DeepEqual(first, res) {
			t.Errorf("%s: answer differs: %+v vs %+v", name, res, first)
		}
	}
}

func TestDiscountRouteGuards(t *testing.T) {
	h := discountRouteHost(t, springCode)
	res := send(t, post{pattern: routeDiscount, body: form("code", "SPRING10"),
		headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "Sec-Fetch-Site": "cross-site"}})
	if res.Status != 403 || len(res.SetCookies) != 0 {
		t.Errorf("cross-site = %d %+v, want 403 and no cookie", res.Status, res.SetCookies)
	}
	if len(h.calls) != 0 {
		t.Errorf("cross-site made %d host calls", len(h.calls))
	}
	res = send(t, post{pattern: routeDiscount, body: form("code", "SPRING10"), cookies: map[string]string{}})
	wantSee(t, res, "/cart?code=refused", "")
	if _, stored := codeStored(h); stored {
		t.Error("a code was stored without a cart")
	}
}
