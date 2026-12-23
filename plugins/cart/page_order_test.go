package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func orderIn(token string, extra ...string) sdk.PageContext {
	q := map[string]string{"t": token}
	for i := 0; i+1 < len(extra); i += 2 {
		q[extra[i]] = extra[i+1]
	}
	return sdk.PageContext{Path: "/order", Query: q}
}

// orderJSON is a paid delivery order (the brief's J1) with the given fields changed.
func orderJSON(mods map[string]any) string {
	o := map[string]any{
		"id": 7, "number": 1042, "token": testToken, "status": "paid", "hold_state": "sold", "hold_until": "2027-01-01T11:31:00Z", "method": "delivery",
		"zone_id": 3, "rate_key": "t48", "rate_name": "Tracked 48", "country": "GB", "currency": "GBP", "items_total": 2900, "shipping_total": 395,
		"total": 3295, "paid_amount": 3295, "name": "Sam Hill", "ship_line1": "12 Elm Road", "ship_city": "Leeds",
		"lines": []any{
			map[string]any{"pos": 1, "product_id": "p1", "variant_key": "moss", "name": "Waffle tea towel", "variant_label": "Moss", "unit_amount": 1400, "qty": 1},
			map[string]any{"pos": 2, "product_id": "p2", "name": "Smoked sea salt", "unit_amount": 750, "qty": 2},
		},
	}
	for k, v := range mods {
		o[k] = v
	}
	b, _ := json.Marshal(o)
	return string(b)
}

func orderHost(t *testing.T, order string) *coHostT {
	h := newCoHost(t)
	noStripe(t, h)
	h.order = order
	h.settings = `{"currency":"GBP","order_prefix":"HL-","stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	return h
}

func orderHTML(t *testing.T, p sdk.PageContext) string {
	t.Helper()
	out := runFilter(t, p)
	if len(out.Blocks) != 1 || out.Blocks[0].Type != "cart_order" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	return renderSection(t, "cart_order", out.Blocks[0].Content)
}

func wantAll(t *testing.T, html string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(html, w) {
			t.Errorf("html lacks %q:\n%s", w, html)
		}
	}
}

func TestPageOrderPosted(t *testing.T) {
	orderHost(t, orderJSON(nil))
	html := orderHTML(t, orderIn(testToken, "new", "1"))
	wantAll(t, html, "Test mode: no real payments.", "<h2>Order HL-1042 · paid</h2>", "Thank you, Sam. Your order is in.",
		`<li class="cart-step is-current">Paid</li><li class="cart-step">Packing</li><li class="cart-step">Shipped</li>`,
		"Waffle tea towel, Moss</dt><dd>£14.00", "Smoked sea salt × 2</dt><dd>£15.00", "Tracked 48</dt><dd>£3.95", `<p class="cart-total">Paid £32.95</p>`,
		"Going to 12 Elm Road, Leeds. We&#39;ll email the tracking link when it leaves the shop.", "Keep the email we sent: its link brings you back here.")
	if strings.Contains(html, "cart-flag") {
		t.Error("a normal order shows the address flag")
	}
	golden(t, "cart_order_posted", html)
	// Without new=1 there is no thank-you.
	if strings.Contains(orderHTML(t, orderIn(testToken)), "Thank you") {
		t.Error("thank-you without new=1")
	}
}

func TestPageOrderPickup(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"status": "ready", "method": "collection", "rate_name": "", "shipping_total": 0, "total": 2900, "paid_amount": 2900,
		"pickup": map[string]any{"name": "Harrow Lane shop", "address": "14 Harrow Lane", "hours": "Mon-Sat 9-5", "instructions": "Ask at the till", "ready_text": "ready in about 2 hours"}}))
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, "Order HL-1042 · ready to collect", `<li class="cart-step is-done">Paid</li><li class="cart-step is-current">Ready</li><li class="cart-step">Collected</li>`,
		"Collect from Harrow Lane shop</dt><dd>free", "<p>14 Harrow Lane</p>", "<p>Mon-Sat 9-5</p>", "<p>Ask at the till</p>")
	if strings.Contains(html, "Going to") {
		t.Error("a collection order shows a delivery address")
	}
	golden(t, "cart_order_pickup", html)
}

func TestPageOrderAddressCheck(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"address_check": true}))
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, `<p class="cart-flag is-address-check">Paid, check address</p>`)
	golden(t, "cart_order_address_check", html)
}

func TestPageOrderPending(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"status": "pending", "hold_state": "held", "number": 0, "paid_amount": nil, "name": ""}))
	html := orderHTML(t, orderIn(testToken, "new", "1"))
	wantAll(t, html, "<h2>Your order</h2>", "We are confirming your payment. Refresh this page in a moment.", "Total £32.95")
	if strings.Contains(html, "cart-steps") || strings.Contains(html, "Thank you") {
		t.Errorf("pending order = %s", html)
	}
	golden(t, "cart_order_pending", html)
}

// An expired order is also where a late or delayed payment waits, so the page
// must not tell the buyer that nothing was charged.
func TestPageOrderExpiredDoesNotDenyAPayment(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"status": "expired", "hold_state": "released", "number": 0, "paid_amount": nil, "name": ""}))
	html := orderHTML(t, orderIn(testToken, "new", "1"))
	wantAll(t, html, "This order is not confirmed yet.", "Total £32.95")
	if strings.Contains(html, "nothing was charged") {
		t.Errorf("expired order denies a charge:\n%s", html)
	}
}

func TestPageOrderSteps(t *testing.T) {
	for _, c := range []struct {
		method, status, want string
	}{
		{"delivery", "paid_short", `is-current">Paid`},
		{"delivery", "shipped", `is-current">Shipped`},
		{"collection", "collected", `is-current">Collected`},
		{"collection", "paid", `is-current">Paid`},
	} {
		orderHost(t, orderJSON(map[string]any{"status": c.status, "method": c.method}))
		html := orderHTML(t, orderIn(testToken))
		if !strings.Contains(html, c.want) || strings.Count(html, "is-current") != 1 {
			t.Errorf("%s %s: %s", c.method, c.status, html)
		}
	}
	for _, status := range []string{"refunded", "cancelled"} {
		orderHost(t, orderJSON(map[string]any{"status": status}))
		html := orderHTML(t, orderIn(testToken))
		if strings.Contains(html, "cart-steps") || !strings.Contains(html, "· "+status) {
			t.Errorf("%s: %s", status, html)
		}
	}
	// A shipped order links its tracking page when it is a web address.
	orderHost(t, orderJSON(map[string]any{"status": "shipped", "tracking_url": "https://track.example/x?id=1"}))
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, `href="https://track.example/x?id=1"`)
	if strings.Contains(html, "email the tracking link") {
		t.Error("a shipped order still promises the tracking link")
	}
	orderHost(t, orderJSON(map[string]any{"status": "shipped", "tracking_url": "javascript:alert(1)"}))
	if html := orderHTML(t, orderIn(testToken)); strings.Contains(html, "javascript") || strings.Contains(html, "Track your parcel") {
		t.Errorf("bad tracking url = %s", html)
	}
	// A link kept from before 0.2 may be http or carry a user name: not linked.
	for _, old := range []string{"http://track.example/x", "https://user:pw@track.example/x"} {
		orderHost(t, orderJSON(map[string]any{"status": "shipped", "tracking_url": old}))
		if html := orderHTML(t, orderIn(testToken)); strings.Contains(html, "track.example") {
			t.Errorf("%s is linked: %s", old, html)
		}
	}
}

func TestPageOrderAnonymised(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"anonymised_at": "2027-01-01T00:00:00Z", "name": "", "ship_line1": "", "ship_city": "", "address_check": true}))
	html := orderHTML(t, orderIn(testToken, "new", "1"))
	wantAll(t, html, "Waffle tea towel, Moss", "Order HL-1042 · paid", "is-current")
	for _, bad := range []string{"Thank you", "Going to", "Keep the email"} {
		if strings.Contains(html, bad) {
			t.Errorf("anonymised order shows %q", bad)
		}
	}
}

func TestPageOrderNotFound(t *testing.T) {
	h := orderHost(t, "null")
	out := runFilter(t, orderIn(testToken))
	if out.Blocks[0].Type != "cart_notice" || !strings.Contains(renderSection(t, "cart_notice", out.Blocks[0].Content), "Order not found.") {
		t.Errorf("blocks = %+v", out.Blocks)
	}
	h.calls = nil
	for _, tok := range []string{"", "0000", "0123456789ABCDEF0123456789ABCDEF", "' OR 1=1 --"} {
		out := runFilter(t, orderIn(tok))
		if out.Blocks[0].Type != "cart_notice" {
			t.Errorf("%q block = %s", tok, out.Blocks[0].Type)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("garbled tokens made %d database calls", len(h.calls))
	}
	// A live key shows no test banner; a host error leaves the page alone.
	h = orderHost(t, orderJSON(nil))
	h.settings = `{"currency":"GBP","stripe_secret_key":"sk_live_abcdefghij12","stripe_webhook_secret":"` + coHook + `"}`
	if strings.Contains(orderHTML(t, orderIn(testToken)), "cart-testmode") {
		t.Error("live key shows the test banner")
	}
	h.order = "bad"
	if out := runFilter(t, orderIn(testToken)); len(out.Blocks) != 0 {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

func TestPageOrderTaxRowOnlyWhenExclusive(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"tax_included": 659, "total": 3954, "paid_amount": 3954}))
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, "Tracked 48</dt><dd>£3.95", "Tax</dt><dd>£6.59", `<p class="cart-total">Paid £39.54</p>`)

	// prices that include the tax: the stored tax is inside the total, no extra row
	orderHost(t, orderJSON(map[string]any{"tax_included": 549}))
	if html := orderHTML(t, orderIn(testToken)); strings.Contains(html, "Tax</dt>") {
		t.Errorf("an inclusive order shows a Tax row: %s", html)
	}
}

// A back-ordered line says so with the variant's own text, else the plain
// word. The texts cost one statement, and none when no line is back-ordered.
func TestPageOrderBackorderedLine(t *testing.T) {
	lines := []any{
		map[string]any{"pos": 1, "product_id": "p1", "variant_key": "moss", "name": "Waffle tea towel", "variant_label": "Moss", "unit_amount": 1400, "qty": 1, "backordered": true},
		map[string]any{"pos": 2, "product_id": "p2", "name": "Smoked sea salt", "unit_amount": 750, "qty": 2, "backordered": true},
		map[string]any{"pos": 3, "product_id": "p3", "name": "Mug", "unit_amount": 500, "qty": 1},
	}
	h := orderHost(t, orderJSON(map[string]any{"lines": lines}))
	inner := h.answer
	reads := 0
	h.answer = func(c call) (string, error) {
		if c.sql == sqlBackorderTexts {
			reads++
			if args, _ := c.args[0].(string); !strings.Contains(args, `"p":"p1"`) || strings.Contains(args, `"p3"`) {
				t.Errorf("texts asked for %s", args)
			}
			return `{"p1/moss":"Ships in May"}`, nil
		}
		return inner(c)
	}
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, "Waffle tea towel, Moss (Ships in May)</dt>", "Smoked sea salt × 2 (Back-ordered)</dt>", "<dt>Mug</dt>")
	if reads != 1 {
		t.Errorf("%d text reads, want 1", reads)
	}
	// The read fails: the plain word, the page still renders.
	h.answer = func(c call) (string, error) {
		if c.sql == sqlBackorderTexts {
			return "", hostErrText("database: down")
		}
		return inner(c)
	}
	wantAll(t, orderHTML(t, orderIn(testToken)), "Waffle tea towel, Moss (Back-ordered)</dt>")
}

func TestPageOrderWithoutBackorderReadsNoTexts(t *testing.T) {
	h := orderHost(t, orderJSON(nil))
	orderHTML(t, orderIn(testToken))
	for _, c := range h.calls {
		if c.sql == sqlBackorderTexts {
			t.Error("the texts were read for an order with no back-ordered line")
		}
	}
}

func TestPGBackorderTexts(t *testing.T) {
	assertGuardWords(t, sqlBackorderTexts)
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1, oversell, oversell_text) VALUES ('p1', 'a', 'A', 'continue', 'Ships in May'), ('p1', 'b', 'B', 'continue', ''), ('p2', 'a', 'A', 'continue', 'other')`)
	got := backorderTexts([][2]string{{"p1", "a"}, {"p1", "b"}, {"p1", "gone"}})
	if len(got) != 1 || got["p1/a"] != "Ships in May" {
		t.Errorf("texts = %v", got)
	}
	if backorderLabel(got, "p1", "b") != "Back-ordered" || backorderLabel(got, "p1", "a") != "Ships in May" {
		t.Error("label fallback")
	}
}

const dlMediaA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

// digitalOrderJSON is a paid digital order with one file, used 1 of 5 times.
func digitalOrderJSON(mods map[string]any) string {
	m := map[string]any{
		"method": "digital", "rate_key": "", "rate_name": "", "shipping_total": 0, "items_total": 1400, "total": 1400, "paid_amount": 1400,
		"ship_line1": "", "ship_city": "", "digital_consent_at": "2027-01-01T11:00:00Z",
		"lines":     []any{map[string]any{"pos": 1, "product_id": "p1", "variant_key": "pdf", "name": "Garden guide", "variant_label": "PDF", "unit_amount": 1400, "qty": 1}},
		"downloads": []any{map[string]any{"pos": 1, "media_id": dlMediaA, "used": 1, "max_uses": 5, "until": "2027-01-31T12:00:00Z"}},
	}
	for k, v := range mods {
		m[k] = v
	}
	return orderJSON(m)
}

func TestPageOrderDownloads(t *testing.T) {
	orderHost(t, digitalOrderJSON(nil))
	html := orderHTML(t, orderIn(testToken, "new", "1"))
	link := "/p/cart/dl/" + dlToken(testToken, 1, dlMediaA)
	wantAll(t, html, "Thank you, Sam. Your order is in.", "<h3>Your downloads</h3>",
		`<a class="cart-button" href="`+link+`" rel="nofollow">Download Garden guide, PDF</a> 4 of 5 downloads left, until 31 January`,
		"Each click makes a fresh 10-minute link.", "On 1 Jan 2027 at 11:00 UTC you asked for the download to start now")
	for _, banned := range []string{"/-/pm/", "Going to", "cart-steps", "Tracked 48"} {
		if strings.Contains(html, banned) {
			t.Errorf("the page holds %q", banned)
		}
	}
	golden(t, "cart_order_downloads", html)
}

func TestPageOrderDownloadsSpentShowsNoLink(t *testing.T) {
	orderHost(t, digitalOrderJSON(map[string]any{"downloads": []any{
		map[string]any{"pos": 1, "media_id": dlMediaA, "used": 5, "max_uses": 5, "until": "2027-01-31T12:00:00Z"},
		map[string]any{"pos": 1, "media_id": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "used": 0, "max_uses": 5, "until": "2026-12-31T12:00:00Z"},
	}}))
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, "Garden guide, PDF (file 1 of 2) Used up or expired", "Garden guide, PDF (file 2 of 2) Used up or expired")
	if strings.Contains(html, "/p/cart/dl/") {
		t.Errorf("a spent file keeps its link: %s", html)
	}
}

func TestPageOrderDownloadsHiddenWhenClosed(t *testing.T) {
	for name, mods := range map[string]map[string]any{
		"refunded":   {"status": "refunded"},
		"cancelled":  {"status": "cancelled"},
		"anonymised": {"anonymised_at": "2027-01-01T00:00:00Z", "name": ""},
	} {
		orderHost(t, digitalOrderJSON(mods))
		html := orderHTML(t, orderIn(testToken))
		if strings.Contains(html, "Your downloads") || strings.Contains(html, "/p/cart/dl/") {
			t.Errorf("%s order lists downloads", name)
		}
	}
}

func TestPageOrderShowsTheDownloadMessage(t *testing.T) {
	orderHost(t, digitalOrderJSON(nil))
	p := orderIn(testToken)
	p.Cookies = map[string]string{"msg": "dl"}
	out := runFilter(t, p)
	html := renderSection(t, "cart_order", out.Blocks[0].Content)
	wantAll(t, html, `<p class="cart-notice" role="alert">This download is used up or has expired. Please contact the shop.</p>`)
	if len(out.SetCookies) != 1 || out.SetCookies[0].Name != "msg" || out.SetCookies[0].MaxAge != 1 {
		t.Errorf("the message cookie is not cleared: %+v", out.SetCookies)
	}
}

func TestPageOrderGiftCardPart(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"giftcard_id": 9, "giftcard_total": 2000, "paid_amount": 1295, "gift_last4": "CDEF"}))
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, "Paid by gift card</dt><dd>£20.00", "Paid by card (Stripe)</dt><dd>£12.95", `<p class="cart-total">Total £32.95</p>`)
	if strings.Contains(html, "CDEF") {
		t.Error("the page shows the card")
	}
	golden(t, "cart_order_giftcard", html)
}

func TestPageOrderGiftCardPaysWhole(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"giftcard_id": 9, "giftcard_total": 3295, "paid_amount": 0}))
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, "Paid by gift card</dt><dd>£32.95", `<p class="cart-total">Total £32.95</p>`)
	if strings.Contains(html, "Stripe") {
		t.Errorf("a full cover shows a Stripe row:\n%s", html)
	}
}

func TestPageOrderGiftCardLines(t *testing.T) {
	line := map[string]any{"pos": 1, "product_id": "g", "name": "Gift card", "unit_amount": 5000, "qty": 1}
	orderHost(t, orderJSON(map[string]any{"method": "digital", "items_total": 5000, "shipping_total": 0, "total": 5000, "paid_amount": 5000, "lines": []any{line},
		"sold_cards": []any{map[string]any{"id": 4, "pos": 1, "initial": 5000, "balance": 5000, "recipient_email": "ann@example.com", "send_at": "2027-02-01T09:00:00Z", "untouched": true}}}))
	html := orderHTML(t, orderIn(testToken))
	wantAll(t, html, "Gift card for ann@example.com, sends 1 Feb 2027</dt><dd>£50.00")
	orderHost(t, orderJSON(map[string]any{"method": "digital", "items_total": 5000, "shipping_total": 0, "total": 5000, "paid_amount": 5000, "lines": []any{line},
		"sold_cards": []any{map[string]any{"id": 4, "pos": 1, "initial": 5000, "balance": 5000, "send_at": "2027-02-01T09:00:00Z", "sent_at": "2027-02-01T09:01:00Z"}}}))
	wantAll(t, orderHTML(t, orderIn(testToken)), "Gift card for you, sent 1 Feb 2027")
}

func TestOrderBasisSkipsGiftLines(t *testing.T) {
	o := &orderView{ItemsTotal: 6000, Lines: []orderLine{{Pos: 1, WeightG: 200, Qty: 1}, {Pos: 2, WeightG: 100, Qty: 2}}, SoldCards: []soldCard{{Pos: 2}}}
	if b := orderBasis(o); b.WeightG != 200 {
		t.Errorf("weight = %d, want 200", b.WeightG)
	}
}

func TestPagePayGiftCardToPay(t *testing.T) {
	h := newCoHost(t)
	noStripe(t, h)
	h.order = strings.Replace(coOrder("pending", "held", "2027-01-01T12:31:00Z", 1), `"stripe_session_id":"cs_old"`,
		`"stripe_session_id":"cs_old","stripe_session_url":"https://checkout.stripe.com/c/pay/cs_old","giftcard_id":9,"giftcard_total":500`, 1)
	html := renderSection(t, "cart_pay", runFilter(t, payIn(testToken)).Blocks[0].Content)
	wantAll(t, html, "Gift card</dt><dd>-£5.00", "To pay</dt><dd>£12.95", "Pay £12.95 with Stripe")
}
