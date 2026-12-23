package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// cartEntries answers entities.get for the test products: p1 has two variants
// (moss £14), p2 costs £7.50 with a step of 2.
func cartEntries(args map[string]any) (string, error) {
	switch args["id"] {
	case "p1":
		return `{"id":"p1","schema_slug":"product","name":"Tea towel","status":"published","path":"/products/towel",
 "attributes":{"price":20,"variants":[{"key":"moss","label":"Moss","price":14},{"key":"sand","label":"Sand"}]}}`, nil
	case "p2":
		return `{"id":"p2","schema_slug":"product","name":"Mug","status":"published","path":"/products/mug","attributes":{"price":"7.50","quantity_step":2}}`, nil
	case "draft":
		return `{"id":"draft","schema_slug":"product","name":"Old","status":"draft","path":"/products/old","attributes":{"price":5}}`, nil
	}
	return "", &sdk.HostError{Code: sdk.ErrNotFound}
}

func cartHost(t *testing.T, lines, note string) *routeHost {
	h := newRouteHost(t, routeProduct)
	h.entities = cartEntries
	h.lines = lines
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlCartLive:
			return "true", nil
		case sqlCartLines:
			return h.lines, nil
		case sqlCartNote:
			return fmt.Sprintf("%q", note), nil
		}
		return "null", nil
	}
	return h
}

func cartPageIn() sdk.PageContext {
	return sdk.PageContext{Path: "/cart", Cookies: map[string]string{"cart": liveID}}
}

const twoLines = `[{"product_id":"p1","variant_key":"moss","qty":1,"price_seen":1000},{"product_id":"p2","variant_key":"","qty":2,"price_seen":750}]`

func TestCartPageGoldens(t *testing.T) {
	cartHost(t, twoLines, "Leave by the door")
	out := runFilter(t, cartPageIn())
	if len(out.Blocks) != 1 || out.Blocks[0].Type != "cart_lines" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	html := renderSection(t, "cart_lines", out.Blocks[0].Content)
	for _, want := range []string{"Subtotal</dt><dd>£29.00", "Your cart · 3 items", "£14.00", "<span>£7.50</span>", `value="Leave by the door"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "£15.00</span>") {
		t.Error("a line shows its unit price, not the line total")
	}
	if n := strings.Count(html, "Price updated"); n != 1 {
		t.Errorf("%d price updates, want 1", n)
	}
	if strings.Contains(html, "cart-gap") {
		t.Error("no gap line without a free-delivery threshold")
	}
	for _, want := range []string{
		`aria-label="Remove Tea towel, Moss"`, `aria-label="Increase quantity of Tea towel, Moss"`, `aria-label="Decrease quantity of Mug"`,
		// A disabled button keeps its name.
		`aria-label="Decrease quantity of Tea towel, Moss" disabled>-`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	golden(t, "cart_lines_basic", html)

	h := cartHost(t, `[]`, "")
	h.live = false
	h.answer = func(c call) (string, error) { return "false", nil }
	out = runFilter(t, cartPageIn())
	golden(t, "cart_lines_empty", renderSection(t, "cart_notice", out.Blocks[0].Content))
	if out.Blocks[0].Type != "cart_notice" {
		t.Errorf("empty cart block = %s", out.Blocks[0].Type)
	}
}

// The kit page's anchor block is replaced and keeps its id; without one a block is appended.
func TestCartPagePlacement(t *testing.T) {
	cartHost(t, twoLines, "")
	p := cartPageIn()
	p.Blocks = []sdk.Block{{ID: "h", Type: "hero"}, {ID: "anchor1", Type: "content", Title: "Cart", Fields: map[string]any{"anchor": "cart"}}}
	out := runFilter(t, p)
	if len(out.Blocks) != 2 || out.Blocks[1].ID != "anchor1" || out.Blocks[1].Type != "cart_lines" || out.Blocks[1].Title != "Cart" || out.Blocks[0].Type != "hero" {
		t.Errorf("blocks = %+v", out.Blocks)
	}
	p.Blocks = []sdk.Block{{ID: "h", Type: "hero"}}
	out = runFilter(t, p)
	if len(out.Blocks) != 2 || out.Blocks[1].Type != "cart_lines" {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

func TestCartPageSteps(t *testing.T) {
	cartHost(t, `[{"product_id":"p2","variant_key":"","qty":2,"price_seen":750},{"product_id":"p1","variant_key":"moss","qty":99,"price_seen":1400}]`, "")
	html := renderSection(t, "cart_lines", runFilter(t, cartPageIn()).Blocks[0].Content)
	// Mug in steps of 2: minus would leave 0, so it is disabled; plus goes to 4.
	if !strings.Contains(html, `value="0"><button class="cart-button" type="submit" aria-label="Decrease quantity of Mug" disabled>-`) {
		t.Errorf("minus of the smallest line is not disabled:\n%s", html)
	}
	if !strings.Contains(html, `value="4"><button class="cart-button" type="submit" aria-label="Increase quantity of Mug">+`) {
		t.Errorf("plus of the mug missing:\n%s", html)
	}
	if !strings.Contains(html, `" disabled>+`) {
		t.Errorf("plus at the cap is not disabled:\n%s", html)
	}
}

// A product that is gone stays out of the subtotal and keeps a Remove button.
func TestCartPageGoneAndUnread(t *testing.T) {
	h := cartHost(t, `[{"product_id":"p2","variant_key":"","qty":2,"price_seen":750},{"product_id":"draft","variant_key":"","qty":1,"price_seen":500},{"product_id":"p1","variant_key":"sand","qty":1,"price_seen":2000},{"product_id":"p1","variant_key":"zzz","qty":1,"price_seen":2000}]`, "")
	out := runFilter(t, cartPageIn())
	html := renderSection(t, "cart_lines", out.Blocks[0].Content)
	if !strings.Contains(html, "Subtotal</dt><dd>£35.00") || strings.Count(html, "No longer available") != 2 || strings.Count(html, "/p/cart/remove") != 4 {
		t.Errorf("html = %s", html)
	}
	if n := strings.Count(html, `aria-label="Remove This item"`); n != 2 {
		t.Errorf("%d named Remove buttons on gone lines, want 2", n)
	}
	h.entities = func(map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	out = runFilter(t, cartPageIn())
	html = renderSection(t, "cart_lines", out.Blocks[0].Content)
	if !strings.Contains(html, "Price not available right now") || !strings.Contains(html, "Something went wrong") || !strings.Contains(html, "Subtotal</dt><dd>£0.00") {
		t.Errorf("unread html = %s", html)
	}
}

// One entry read per distinct product, not per line.
func TestCartPageReadsEachProductOnce(t *testing.T) {
	var parts []string
	for i := range maxLines {
		parts = append(parts, fmt.Sprintf(`{"product_id":"p%d","variant_key":"","qty":1,"price_seen":500}`, i))
	}
	h := cartHost(t, "["+strings.Join(parts, ",")+"]", "")
	h.entities = func(args map[string]any) (string, error) {
		return fmt.Sprintf(`{"id":%q,"schema_slug":"product","name":"N","status":"published","path":"/products/n","attributes":{"price":5}}`, args["id"]), nil
	}
	out := runFilter(t, cartPageIn())
	if h.entityCalls > 50 || out.Blocks[0].Content["subtotal_text"] != "£250.00" {
		t.Errorf("%d entry reads, subtotal %v", h.entityCalls, out.Blocks[0].Content["subtotal_text"])
	}
	h.entityCalls = 0
	same := `[{"product_id":"p1","variant_key":"moss","qty":1,"price_seen":1400},{"product_id":"p1","variant_key":"sand","qty":1,"price_seen":2000}]`
	h.lines = same
	h.entities = cartEntries
	runFilter(t, cartPageIn())
	if h.entityCalls != 1 {
		t.Errorf("%d entry reads for one product", h.entityCalls)
	}
}

// Past the time budget the remaining products are not read.
func TestCartPageBudget(t *testing.T) {
	h := cartHost(t, twoLines, "")
	orig := now
	t.Cleanup(func() { now = orig })
	tick := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { tick = tick.Add(time.Second); return tick }
	out := runFilter(t, cartPageIn())
	if h.entityCalls != 1 {
		t.Errorf("%d entry reads after the budget, want 1", h.entityCalls)
	}
	if !strings.Contains(renderSection(t, "cart_lines", out.Blocks[0].Content), "Price not available right now") {
		t.Error("the unread line shows no price")
	}
}

func TestCartPageMessageCookie(t *testing.T) {
	cartHost(t, twoLines, "")
	p := cartPageIn()
	p.Cookies["msg"] = "stock3"
	out := runFilter(t, p)
	if len(out.SetCookies) != 1 || out.SetCookies[0].Name != "msg" || out.SetCookies[0].MaxAge != 1 {
		t.Errorf("cookies = %+v", out.SetCookies)
	}
	if html := renderSection(t, "cart_lines", out.Blocks[0].Content); !strings.Contains(html, `<p class="cart-notice" role="alert">Only 3 left.</p>`) {
		t.Errorf("html = %s", html)
	}
	// An empty cart shows the message with the empty notice.
	h := cartHost(t, `[]`, "")
	h.live = false
	h.answer = func(call) (string, error) { return "false", nil }
	out = runFilter(t, p)
	if html := renderSection(t, "cart_notice", out.Blocks[0].Content); !strings.Contains(html, "Only 3 left. Your cart is empty.") {
		t.Errorf("html = %s", html)
	}
}

func TestCartPageNeverWritesOrMints(t *testing.T) {
	h := cartHost(t, twoLines, "")
	p := cartPageIn()
	delete(p.Cookies, "cart")
	out := runFilter(t, p)
	if out.Blocks[0].Type != "cart_notice" || len(out.SetCookies) != 0 || len(h.calls) != 0 || h.entityCalls != 0 {
		t.Errorf("no cart cookie: %+v, %d calls", out, len(h.calls))
	}
	runFilter(t, cartPageIn())
	if n := len(h.execs()); n != 0 {
		t.Errorf("%d writes on a page view", n)
	}
}

func TestCartPageFailsOpen(t *testing.T) {
	h := cartHost(t, twoLines, "")
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	p := cartPageIn()
	p.Blocks = []sdk.Block{{ID: "a", Type: "content", Fields: map[string]any{"anchor": "cart"}}}
	if out := runFilter(t, p); out.Blocks[0].Type != "content" {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

// The gap line is built from the home zone's free-delivery threshold.
func TestCartGapDisplay(t *testing.T) {
	if got := gapText(2100, "UK", "GBP"); got != "£21 more for free UK delivery" {
		t.Errorf("gap = %q", got)
	}
	if got := gapText(2150, "", "GBP"); got != "£21.50 more for free delivery" {
		t.Errorf("gap = %q", got)
	}
	html := renderSection(t, "cart_lines", map[string]any{"count_text": "Your cart · 1 item", "subtotal_text": "£29.00", "gap_text": gapText(2100, "UK", "GBP")})
	if !strings.Contains(html, `<p class="cart-gap">£21 more for free UK delivery</p>`) {
		t.Errorf("html = %s", html)
	}
}

// With a home zone that has a free_over rate the cart page shows the gap.
func TestCartPageGapFromHomeZone(t *testing.T) {
	h := cartHost(t, twoLines, "")
	h.settings = `{"currency":"GBP","shop_country":"GB"}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlZones {
			return `[{"id":1,"name":"UK","countries":["GB"],"rates":[{"key":"std","name":"Standard","amount":495,"free_over":5000}],"regions":[]}]`, nil
		}
		return inner(c)
	}
	out := runFilter(t, cartPageIn())
	html := renderSection(t, "cart_lines", out.Blocks[0].Content)
	if !strings.Contains(html, `<p class="cart-gap">£21 more for free UK delivery</p>`) {
		t.Errorf("html = %s", html)
	}
}

// The cart page keeps its lines when the note cannot be read, and with a note
// that starts with a bracket.
func TestCartPageNoteTrouble(t *testing.T) {
	for _, note := range []string{"[Gift] no receipt", "{no prices}"} {
		cartHost(t, twoLines, note)
		out := runFilter(t, cartPageInWithAnchor())
		if !strings.Contains(fmt.Sprint(out.Blocks), "Mug") {
			t.Errorf("note %q: lines missing: %+v", note, out.Blocks)
		}
	}
	h := cartHost(t, twoLines, "")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCartNote {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(c)
	}
	out := runFilter(t, cartPageInWithAnchor())
	if !strings.Contains(fmt.Sprint(out.Blocks), "Mug") {
		t.Errorf("failed note read dropped the lines: %+v", out.Blocks)
	}
}

func cartPageInWithAnchor() sdk.PageContext {
	p := cartPageIn()
	p.Blocks = []sdk.Block{{ID: "a", Type: "content", Fields: map[string]any{"anchor": "cart"}}}
	return p
}

// The Client view basket: 72.00 + 24.00, 10% off the knitwear collection,
// and the free-delivery gap measured on the discounted subtotal.
func TestCartPageDiscountGolden(t *testing.T) {
	h := cartHost(t, `[{"product_id":"jumper","variant_key":"","qty":1,"price_seen":7200},{"product_id":"scarf","variant_key":"","qty":1,"price_seen":2400}]`, "")
	h.settings = `{"currency":"GBP","shop_country":"GB"}`
	h.entities = func(args map[string]any) (string, error) {
		prices := map[any]string{"jumper": "72", "scarf": "24"}
		return `{"id":"` + args["id"].(string) + `","schema_slug":"product","name":"` + map[any]string{"jumper": "Fisherman jumper", "scarf": "Ribbed scarf"}[args["id"]] + `","status":"published","path":"/products/x","attributes":{"price":` + prices[args["id"]] + `}}`, nil
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlCartCode:
			return `"SPRING10"`, nil
		case sqlLiveDiscounts:
			return `[{"id":3,"code":"SPRING10","title":"10% off knitwear","type":"percent","scope":"collections","value":1000,"scope_ids":["7"],"min_spend":0,"min_qty":0,"starts_at":null,"ends_at":null,"max_uses":0,"uses":0,"once_per_email":false,"active":true}]`, nil
		case sqlCollectionsAll:
			return `[{"id":7,"slug":"knitwear","title":"Knitwear","kind":"manual","match":"all","rules":[],"entry_ids":["jumper","scarf"],"sort":"manual","published":false,"updated_at":""}]`, nil
		case sqlZones:
			return `[{"id":1,"name":"UK","countries":["GB"],"rates":[{"key":"std","name":"Standard","amount":495,"free_over":10000}],"regions":[]}]`, nil
		}
		return inner(c)
	}
	p := cartPageIn()
	p.Query = map[string]string{qCode: codeApplied}
	html := renderSection(t, "cart_lines", runFilter(t, p).Blocks[0].Content)
	for _, want := range []string{"SPRING10 applied: 10% off knitwear", "<dt>SPRING10</dt><dd>-£9.60</dd>", "Total before delivery</dt><dd>£86.40", "£13.60 more for free UK delivery"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	golden(t, "cart_lines_discount", html)
}

func TestCartPagePWYWLine(t *testing.T) {
	h := cartHost(t, `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":1200,"pwyw":1200}]`, "")
	h.variants = func(call) (string, error) {
		return `{"variants":[{"key":"moss","option1":"Moss","pwyw_min":500,"pwyw_suggested":1200,"position":1}]}`, nil
	}
	html := renderSection(t, "cart_lines", runFilter(t, cartPageIn()).Blocks[0].Content)
	if !strings.Contains(html, "£12.00") || !strings.Contains(html, "Subtotal</dt><dd>£24.00") {
		t.Errorf("html = %s", html)
	}
	h.lines = `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":400,"pwyw":400}]`
	html = renderSection(t, "cart_lines", runFilter(t, cartPageIn()).Blocks[0].Content)
	if !strings.Contains(html, "Please enter an amount within the allowed range.") || !strings.Contains(html, "Subtotal</dt><dd>£0.00") {
		t.Errorf("out of range html = %s", html)
	}
}

// giftCardCartHost serves the two line cart (29.00) with a card applied: the
// cart names one, and card is the live card it resolves to ("null" for none).
func giftCardCartHost(t *testing.T, card string) *routeHost {
	h := cartHost(t, twoLines, "")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCartCard {
			return `{"applied":true,"card":` + card + `}`, nil
		}
		return inner(c)
	}
	return h
}

func TestCartPageGiftCardPart(t *testing.T) {
	giftCardCartHost(t, `{"id":7,"balance":1000,"last4":"4HTE","expires_at":null}`)
	html := renderSection(t, "cart_lines", runFilter(t, cartPageIn()).Blocks[0].Content)
	for _, want := range []string{"<dt>Gift card ••••4HTE</dt><dd>-£10.00</dd>", "<dt>To pay</dt><dd>£19.00</dd>",
		"Card balance after this order: £0.00", `name="remove" value="1"`, "Gift card ••••4HTE applied"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "Use card") {
		t.Error("the card form shows next to an applied card")
	}
	golden(t, "cart_lines_giftcard", html)
}

func TestCartPageGiftCardCoversTheCart(t *testing.T) {
	giftCardCartHost(t, `{"id":7,"balance":5000,"last4":"4HTE","expires_at":null}`)
	html := renderSection(t, "cart_lines", runFilter(t, cartPageIn()).Blocks[0].Content)
	for _, want := range []string{"<dd>-£29.00</dd>", "<dt>To pay</dt><dd>£0.00</dd>", "Card balance after this order: £21.00"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
}

// A card that is no longer live, or that Stripe Tax could not take in part,
// leaves no row; the page offers the form and writes nothing.
func TestCartPageDeadGiftCardShowsNoRow(t *testing.T) {
	h := giftCardCartHost(t, `null`)
	html := renderSection(t, "cart_lines", runFilter(t, cartPageIn()).Blocks[0].Content)
	for _, bad := range []string{"••••", "To pay", "balance after"} {
		if strings.Contains(html, bad) {
			t.Errorf("html has %q", bad)
		}
	}
	wantAll(t, html, `<form class="cart-gc" action="/p/cart/gift-card/apply"`, "Use card")
	if len(h.execs()) != 0 {
		t.Errorf("the page wrote: %+v", h.execs())
	}
	h = giftCardCartHost(t, `{"id":7,"balance":1000,"last4":"4HTE","expires_at":null}`)
	h.settings = `{"currency":"GBP","tax_mode":"stripe"}`
	if html := renderSection(t, "cart_lines", runFilter(t, cartPageIn()).Blocks[0].Content); strings.Contains(html, "••••") {
		t.Error("a part card shows under Stripe Tax")
	}
}

const restoredCart = "abcdefabcdefabcdefabcdefabcdefab"

func restoreHost(t *testing.T, answer func(call) (string, error)) *routeHost {
	h := cartHost(t, twoLines, "")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRestoreCart {
			if answer == nil {
				return `"` + restoredCart + `"`, nil
			}
			return answer(c)
		}
		return inner(c)
	}
	return h
}

func restoreIn(token string) sdk.PageContext {
	return sdk.PageContext{Path: "/cart", Query: map[string]string{"t": token}, Cookies: map[string]string{"cart": liveID}}
}

func TestRestoreCartSetsTheCookieAndShowsTheLines(t *testing.T) {
	h := restoreHost(t, nil)
	token := "0123456789abcdef0123456789abcdef"
	out := runFilter(t, restoreIn(token))
	var got *sdk.SetCookie
	for i, c := range out.SetCookies {
		if c.Name == cookieCart {
			got = &out.SetCookies[i]
		}
	}
	if got == nil || got.Value != restoredCart || got.MaxAge != cartMaxAge {
		t.Fatalf("cookies = %+v", out.SetCookies)
	}
	if len(out.Blocks) != 1 || out.Blocks[0].Type != "cart_lines" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	if !strings.Contains(renderSection(t, "cart_lines", out.Blocks[0].Content), "£14.00") {
		t.Error("the lines are not priced from the entries")
	}
	var restore, lines []any
	for _, c := range h.calls {
		switch c.sql {
		case sqlRestoreCart:
			restore = c.args
		case sqlCartLines:
			lines = c.args
		}
		if c.fn == sdk.FnDBExec {
			t.Errorf("a page view wrote: %.60s", c.sql)
		}
	}
	if restore == nil || restore[0] != tokenHash(token) || restore[1] != stamp(now()) {
		t.Errorf("restore args = %v", restore)
	}
	if lines == nil || lines[0] != restoredCart {
		t.Errorf("the lines were read for %v, want the restored cart", lines)
	}
	// Opening the link again sets the same cookie again.
	again := runFilter(t, restoreIn(token))
	if c, ok := func() (sdk.SetCookie, bool) {
		for _, c := range again.SetCookies {
			if c.Name == cookieCart {
				return c, true
			}
		}
		return sdk.SetCookie{}, false
	}(); !ok || c.Value != restoredCart {
		t.Errorf("second open cookies = %+v", again.SetCookies)
	}
	assertGuardWords(t, sqlRestoreCart)
}

func TestRestoreCartChangesNothingForAnUnknownOrBrokenToken(t *testing.T) {
	for name, tc := range map[string]struct {
		token  string
		answer func(call) (string, error)
		asked  bool
	}{
		"unknown":   {"0123456789abcdef0123456789abcdef", func(call) (string, error) { return "null", nil }, true},
		"host down": {"0123456789abcdef0123456789abcdef", func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }, true},
		"bad id":    {"0123456789abcdef0123456789abcdef", func(call) (string, error) { return `"nope"`, nil }, true},
		"malformed": {"zz", nil, false},
		"empty":     {"", nil, false},
	} {
		h := restoreHost(t, tc.answer)
		out := runFilter(t, restoreIn(tc.token))
		for _, c := range out.SetCookies {
			if c.Name == cookieCart {
				t.Errorf("%s: cart cookie set to %q", name, c.Value)
			}
		}
		if len(out.Blocks) != 1 || out.Blocks[0].Type != "cart_lines" {
			t.Errorf("%s: blocks = %+v", name, out.Blocks)
		}
		asked := false
		for _, c := range h.calls {
			asked = asked || c.sql == sqlRestoreCart
			if c.sql == sqlCartLines && c.args[0] != liveID {
				t.Errorf("%s: lines read for %v", name, c.args[0])
			}
		}
		if asked != tc.asked {
			t.Errorf("%s: restore asked = %v", name, asked)
		}
	}
}
