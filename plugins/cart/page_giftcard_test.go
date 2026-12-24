package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func giftPageIn(msg string) sdk.PageContext {
	p := sdk.PageContext{
		Path:   pathGiftCard,
		Blocks: []sdk.Block{{ID: "kit1", Type: "content", Title: "Gift cards", Fields: map[string]any{"anchor": "cart"}}},
	}
	if msg != "" {
		p.Cookies = map[string]string{"msg": msg}
	}
	return p
}

func giftPageHTML(t *testing.T, settings, msg string) (string, sdk.PageContext) {
	t.Helper()
	h := newFakeHost(t)
	h.settings = settings
	out := runFilter(t, giftPageIn(msg))
	if len(out.Blocks) != 1 || out.Blocks[0].Type != secGiftCard || out.Blocks[0].ID != "kit1" || out.Blocks[0].Title != "Gift cards" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	if len(h.calls) != 0 {
		t.Errorf("the page made %d db calls", len(h.calls))
	}
	return renderSection(t, secGiftCard, out.Blocks[0].Content), out
}

func TestPageGiftCardFormGolden(t *testing.T) {
	html, out := giftPageHTML(t, `{"currency":"GBP"}`, "")
	wantAll(t, html, `action="/p/cart/gift-card"`, `name="code"`, `maxlength="64"`, "Check balance")
	if strings.Contains(html, "cart-gc__balance") || strings.Contains(html, "cart-notice") || strings.Contains(html, "valid for") || len(out.SetCookies) != 0 {
		t.Errorf("the plain form shows more:\n%s", html)
	}
	golden(t, "cart_gift_card_form", html)
}

func TestPageGiftCardBalanceOnceThenCleared(t *testing.T) {
	html, out := giftPageHTML(t, `{"currency":"GBP"}`, "gcbal3750")
	wantAll(t, html, `<p class="cart-gc__balance" role="status">Balance £37.50</p>`)
	if n := strings.Count(html, "£37.50"); n != 1 {
		t.Errorf("balance shown %d times", n)
	}
	if len(out.SetCookies) != 1 || out.SetCookies[0] != clearMsg() {
		t.Errorf("cookies = %+v, want the message cleared", out.SetCookies)
	}
	golden(t, "cart_gift_card_balance", html)
}

func TestPageGiftCardNone(t *testing.T) {
	html, out := giftPageHTML(t, `{"currency":"GBP"}`, "gcnone")
	wantAll(t, html, "We could not find a card with that code.")
	if strings.Contains(html, "cart-gc__balance") || len(out.SetCookies) != 1 {
		t.Errorf("html or cookies off: %s %+v", html, out.SetCookies)
	}
}

func TestPageGiftCardIgnoresOtherMessages(t *testing.T) {
	html, _ := giftPageHTML(t, `{"currency":"GBP"}`, "stock3")
	if strings.Contains(html, "cart-notice") || strings.Contains(html, "left") {
		t.Errorf("a foreign message showed:\n%s", html)
	}
}

func TestPageGiftCardExpiryRule(t *testing.T) {
	html, _ := giftPageHTML(t, `{"currency":"GBP","gift_card_expiry_months":12}`, "")
	wantAll(t, html, "Gift cards are valid for 12 months from purchase.")
	html, _ = giftPageHTML(t, `{"currency":"GBP","gift_card_expiry_months":0}`, "")
	if strings.Contains(html, "valid for") {
		t.Errorf("a rule is shown without months:\n%s", html)
	}
}

// The host restores the original block when a plugin block has no content
// after the JSON round trip, so every cart page must send some.
func TestPagesWithoutACookieSendContent(t *testing.T) {
	newFakeHost(t)
	block := []sdk.Block{{ID: "kit1", Type: "content", Fields: map[string]any{"anchor": "cart"}}}
	for _, path := range []string{pathGiftCard, pathOrders, pathUnsubscribe, pathAlert} {
		out := runFilter(t, sdk.PageContext{Path: path, Blocks: block})
		if len(out.Blocks) != 1 || len(out.Blocks[0].Content) == 0 {
			t.Errorf("%s: blocks = %+v, want a block with content", path, out.Blocks)
		}
	}
	html, _ := giftPageHTML(t, `{"currency":"GBP"}`, "")
	wantAll(t, html, `action="/p/cart/gift-card"`, `name="code"`, "Check balance")
}
