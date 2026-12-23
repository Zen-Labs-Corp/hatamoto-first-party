package main

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// giftRouteHost serves the guard: fails is the cart's counter, card the live
// card the lookup finds ("null" for none).
func giftRouteHost(t *testing.T, fails, card string) *routeHost {
	h := newRouteHost(t, routeProduct)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlGiftFails:
			return fails, nil
		case sqlLiveCard:
			return card, nil
		case sqlGiftFail:
			return "1", nil
		}
		return "null", nil
	}
	return h
}

const liveCardRow = `{"id":7,"balance":3750,"last4":"CDEF","expires_at":null}`

func TestGiftBalanceCheckLive(t *testing.T) {
	h := giftRouteHost(t, "0", liveCardRow)
	res := send(t, post{pattern: routeGiftCard, body: form("code", testGiftCode)})
	wantSee(t, res, "/gift-card", "gcbal3750")
	if len(res.SetCookies) != 1 {
		t.Errorf("cookies = %+v, want the message only", res.SetCookies)
	}
	if strings.Contains(res.Headers["Location"], "0123") || h.execs() != nil {
		t.Errorf("location %q, %d writes", res.Headers["Location"], len(h.execs()))
	}
}

func TestGiftBalanceCheckClampsTheMessage(t *testing.T) {
	giftRouteHost(t, "0", `{"id":7,"balance":1000000000,"last4":"CDEF","expires_at":null}`)
	wantSee(t, send(t, post{pattern: routeGiftCard, body: form("code", testGiftCode)}), "/gift-card", "gcbal999999999")
}

// Unknown, malformed and blocked codes get the same answer.
func TestGiftBalanceCheckRefusalsAreIdentical(t *testing.T) {
	cases := map[string]struct{ fails, card, code string }{
		"unknown":   {"0", "null", testGiftCode},
		"malformed": {"0", liveCardRow, "nope"},
		"empty":     {"0", liveCardRow, ""},
		"blocked":   {"5", liveCardRow, testGiftCode},
	}
	var first sdk.HTTPResponse
	for name, c := range cases {
		giftRouteHost(t, c.fails, c.card)
		res := send(t, post{pattern: routeGiftCard, body: form("code", c.code)})
		wantSee(t, res, "/gift-card", "gcnone")
		if first.Status == 0 {
			first = res
		} else if !reflect.DeepEqual(first, res) {
			t.Errorf("%s: answer differs: %+v vs %+v", name, res, first)
		}
	}
}

func TestGiftBalanceCheckWithoutCartSetsOne(t *testing.T) {
	giftRouteHost(t, "0", "null")
	res := send(t, post{pattern: routeGiftCard, body: form("code", testGiftCode), cookies: map[string]string{}})
	wantSee(t, res, "/gift-card", "gcnone")
	c, ok := cookieNamed(res, "cart")
	if !ok || !validCartID(c.Value) || c.MaxAge != cartMaxAge {
		t.Errorf("cart cookie = %+v (%v)", c, ok)
	}
	res = send(t, post{pattern: routeGiftCard, body: form("code", testGiftCode)})
	if _, ok := cookieNamed(res, "cart"); ok {
		t.Error("a visitor with a cart gets no new cookie")
	}
}

func TestGiftBalanceCheckCrossSite(t *testing.T) {
	h := giftRouteHost(t, "0", liveCardRow)
	res := send(t, post{pattern: routeGiftCard, body: form("code", testGiftCode),
		headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "Sec-Fetch-Site": "cross-site"}})
	if res.Status != 403 || len(res.SetCookies) != 0 || h.total() != 0 {
		t.Errorf("cross-site = %d, %d cookies, %d host calls", res.Status, len(res.SetCookies), h.total())
	}
}
