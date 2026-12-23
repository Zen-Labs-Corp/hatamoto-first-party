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

// applyHost serves a live cart with two lines (items 25.00) and the guard.
func applyHost(t *testing.T, fails, card, settings string) *routeHost {
	h := cartHost(t, twoLines, "")
	h.settings = settings
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlGiftFails:
			return fails, nil
		case sqlLiveCard:
			return card, nil
		case sqlGiftFail:
			return "1", nil
		}
		return inner(c)
	}
	return h
}

func cardStored(h *routeHost) (call, bool) {
	for _, c := range h.execs() {
		if c.sql == sqlSetCartCard {
			return c, true
		}
	}
	return call{}, false
}

func TestApplyGiftCardStoresTheLiveCard(t *testing.T) {
	h := applyHost(t, "0", liveCardRow, `{"currency":"GBP"}`)
	res := send(t, post{pattern: routeGiftCardApply, body: form("code", testGiftCode)})
	wantSee(t, res, "/cart", "")
	c, ok := cardStored(h)
	if !ok || c.args[0] != liveID || c.args[1] != float64(7) && c.args[1] != int64(7) && c.args[1] != 7 {
		t.Errorf("stored = %+v (%v)", c, ok)
	}
	if strings.Contains(res.Headers["Location"], "0123") {
		t.Error("the code is in the Location")
	}
}

func TestApplyGiftCardRemoveClears(t *testing.T) {
	h := applyHost(t, "0", liveCardRow, `{"currency":"GBP"}`)
	wantSee(t, send(t, post{pattern: routeGiftCardApply, body: form("remove", "1")}), "/cart", "")
	c, ok := cardStored(h)
	if !ok || c.args[1] != nil {
		t.Errorf("remove stored %+v (%v), want a NULL card", c, ok)
	}
	for _, x := range h.calls {
		if x.sql == sqlLiveCard {
			t.Error("remove looked a card up")
		}
	}
}

func TestApplyGiftCardRefusalsStoreNothing(t *testing.T) {
	cases := map[string]struct{ fails, card, code string }{
		"unknown": {"0", "null", testGiftCode},
		"bad":     {"0", liveCardRow, "x"},
		"blocked": {"5", liveCardRow, testGiftCode},
	}
	for name, c := range cases {
		h := applyHost(t, c.fails, c.card, `{"currency":"GBP"}`)
		wantSee(t, send(t, post{pattern: routeGiftCardApply, body: form("code", c.code)}), "/cart", "gcnone")
		if _, ok := cardStored(h); ok {
			t.Errorf("%s: a card was stored", name)
		}
		if name == "blocked" {
			for _, x := range h.calls {
				if x.sql == sqlLiveCard {
					t.Error("a blocked cart ran a lookup")
				}
			}
		}
	}
}

func TestApplyGiftCardNeedsALiveCart(t *testing.T) {
	h := applyHost(t, "0", liveCardRow, `{"currency":"GBP"}`)
	wantSee(t, send(t, post{pattern: routeGiftCardApply, body: form("code", testGiftCode), cookies: map[string]string{}}), "/cart", "")
	if _, ok := cardStored(h); ok {
		t.Error("a card was stored without a cart")
	}
}

// With automatic tax a card below the items after discount is refused (D11).
func TestApplyGiftCardStripeTaxNeedsAFullCover(t *testing.T) {
	const small = `{"id":7,"balance":10,"last4":"CDEF","expires_at":null}`
	h := applyHost(t, "0", small, `{"currency":"GBP","tax_mode":"stripe"}`)
	wantSee(t, send(t, post{pattern: routeGiftCardApply, body: form("code", testGiftCode)}), "/cart", "gctax")
	if _, ok := cardStored(h); ok {
		t.Error("a short card was stored under Stripe Tax")
	}
	h = applyHost(t, "0", liveCardRow, `{"currency":"GBP","tax_mode":"stripe"}`) // 37.50 covers 25.00
	wantSee(t, send(t, post{pattern: routeGiftCardApply, body: form("code", testGiftCode)}), "/cart", "")
	if _, ok := cardStored(h); !ok {
		t.Error("a covering card was refused")
	}
	h = applyHost(t, "0", small, `{"currency":"GBP"}`)
	wantSee(t, send(t, post{pattern: routeGiftCardApply, body: form("code", testGiftCode)}), "/cart", "")
	if _, ok := cardStored(h); !ok {
		t.Error("a short card is fine without Stripe Tax")
	}
}

func TestLoadCartCardDecodes(t *testing.T) {
	h := newFakeHost(t)
	for cell, want := range map[string][2]any{
		`null`:                          {false, false},
		`{"applied":false,"card":null}`: {false, false},
		`{"applied":true,"card":null}`:  {true, false},
		`{"applied":true,"card":{"id":7,"balance":5,"last4":"CDEF"}}`: {true, true},
	} {
		answerWith(h, cell)
		card, applied, err := loadCartCard(liveID, "GBP")
		if err != nil || applied != want[0] || (card != nil) != want[1] {
			t.Errorf("%s: card %v applied %v err %v", cell, card, applied, err)
		}
	}
	assertGuardWords(t, sqlCartCard)
	assertGuardWords(t, sqlSetCartCard)
}
