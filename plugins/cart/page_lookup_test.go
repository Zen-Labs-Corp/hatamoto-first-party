package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func lookupIn(extra ...string) sdk.PageContext {
	q := map[string]string{}
	for i := 0; i+1 < len(extra); i += 2 {
		q[extra[i]] = extra[i+1]
	}
	return sdk.PageContext{
		Path:   pathOrders,
		Query:  q,
		Blocks: []sdk.Block{{ID: "kit1", Type: "content", Title: "Your orders", Fields: map[string]any{"anchor": "cart"}}},
	}
}

func lookupHTML(t *testing.T, h *fakeHost, p sdk.PageContext) string {
	t.Helper()
	out := runFilter(t, p)
	if len(out.Blocks) != 1 || out.Blocks[0].Type != secLookup || out.Blocks[0].ID != "kit1" || out.Blocks[0].Title != "Your orders" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	if len(h.calls) != 0 || h.entityCalls != 0 || len(out.SetCookies) != 0 {
		t.Errorf("the lookup page touched the host: %d db calls, %d entity calls, cookies %v", len(h.calls), h.entityCalls, out.SetCookies)
	}
	return renderSection(t, secLookup, out.Blocks[0].Content)
}

func TestPageLookupFormGolden(t *testing.T) {
	h := newFakeHost(t)
	html := lookupHTML(t, h, lookupIn())
	wantAll(t, html, `action="/p/cart/orders"`, `name="email"`, `maxlength="254"`, "Email me my orders")
	if strings.Contains(html, "cart-notice") {
		t.Errorf("the form shows the answer line:\n%s", html)
	}
	golden(t, "cart_lookup_form", html)
}

func TestPageLookupSentGolden(t *testing.T) {
	h := newFakeHost(t)
	html := lookupHTML(t, h, lookupIn(qSent, "1"))
	wantAll(t, html, `class="cart-notice"`, "If we have orders for that address, we have sent links to them.")
	golden(t, "cart_lookup_sent", html)
}

func TestPageLookupOtherSentValues(t *testing.T) {
	h := newFakeHost(t)
	want := lookupHTML(t, h, lookupIn())
	for _, v := range []string{"2", "", "<b>x</b>"} {
		got := lookupHTML(t, h, lookupIn(qSent, v))
		if got != want {
			t.Errorf("sent=%q renders differently:\n%s", v, got)
		}
		if strings.Contains(got, "<b>x") {
			t.Errorf("a query value reached the page")
		}
	}
}
