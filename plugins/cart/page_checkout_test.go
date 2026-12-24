package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func checkoutIn(query map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: "/checkout", Query: query, Cookies: map[string]string{"cart": liveID}}
}

// noStripe fails the test when a page reaches Stripe.
func noStripe(t *testing.T, h *coHostT) {
	t.Cleanup(func() {
		if len(h.fetches) != 0 {
			t.Errorf("a page render called the payment provider %d times", len(h.fetches))
		}
	})
}

func TestPageCheckoutDelivery(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	noStripe(t, h)
	h.settings = `{"currency":"GBP","tax_rate_percent":20,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	out := runFilter(t, checkoutIn(nil))
	if len(out.Blocks) != 1 || out.Blocks[0].Type != "cart_checkout" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	html := renderSection(t, "cart_checkout", out.Blocks[0].Content)
	for _, want := range []string{
		"Delivery · step 1 of 2", "Test mode: no real payments.", `name="country"`, `name="do" value="country"`,
		`value="rate:3:t48" checked> Tracked 48 · £3.95 <span>2-3 working days</span>`, `value="pickup:9"> Collect from Harrow Lane · free <span>14 Harrow Lane, about 2 hours</span>`,
		`name="confirm_0" value="1"> I am over 18.`, `<a href="/terms-of-sale">terms of sale</a>`,
		"Items £29.00 · Delivery £3.95 · Total £32.95 (incl. VAT £5.49)", `name="do" value="pay"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "cart-region") {
		t.Error("a zone without regions asks for a region")
	}
	// The reminder box is optional and starts unticked.
	if !strings.Contains(html, `<label class="cart-remind"><input type="checkbox" name="remind" value="1"> Email me one reminder if I do not finish</label>`) {
		t.Error("no reminder tick")
	}
	if strings.Contains(html, `name="remind" value="1" required`) || strings.Contains(html, `name="remind" value="1" checked`) {
		t.Error("the reminder tick is required or ticked")
	}
	if strings.Contains(html, "cart-review") || strings.Contains(html, "cart-news") {
		t.Error("review or newsletter tick shown by default")
	}
	golden(t, "cart_checkout_delivery", html)
}

func TestPageCheckoutPickupOnly(t *testing.T) {
	h := newCoHost(t, cl("pick", "", 1))
	noStripe(t, h)
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	if strings.Contains(html, "rate:") || !strings.Contains(html, "can only be collected") || !strings.Contains(html, `value="pickup:9" checked>`) {
		t.Errorf("html = %s", html)
	}
	if !strings.Contains(html, "Items £5.00 · Total £5.00") {
		t.Errorf("collection total = %s", html)
	}
	golden(t, "cart_checkout_pickup_only", html)
}

func TestPageCheckoutRegion(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	noStripe(t, h)
	h.country = "US"
	h.settings = `{"currency":"GBP","stripe_automatic_tax":true,"stripe_secret_key":"sk_live_abcdefghij12","stripe_webhook_secret":"` + coHook + `"}`
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	for _, want := range []string{`class="cart-region" name="region"`, `<option value="CA">California</option>`, `<option value="TX">Texas</option>`, `<option value="US" selected>`, "Tax calculated at payment", `value="rate:4:gnd" checked>`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "cart-testmode") {
		t.Error("a live key shows the test banner")
	}
	golden(t, "cart_checkout_region", html)
}

func TestPageCheckoutNotices(t *testing.T) {
	// An empty cart.
	h := newCoHost(t)
	out := runFilter(t, checkoutIn(nil))
	if out.Blocks[0].Type != "cart_notice" {
		t.Errorf("empty cart block = %s", out.Blocks[0].Type)
	}
	// A product that broke its rule since the line was added.
	h = newCoHost(t, cl("step", "", 5))
	out = runFilter(t, checkoutIn(nil))
	html := renderSection(t, "cart_notice", out.Blocks[0].Content)
	if out.Blocks[0].Type != "cart_notice" || !strings.Contains(html, "This item is sold in 6s.") || !strings.Contains(html, `href="/cart"`) {
		t.Errorf("rule notice = %s", html)
	}
	// No zone at all: collection only.
	h = newCoHost(t, cl("p2", "", 1))
	h.zones = "[]"
	h.settings = `{"currency":"GBP"}`
	html = renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	if strings.Contains(html, "rate:") || strings.Contains(html, "Test mode") || !strings.Contains(html, "do not deliver") || !strings.Contains(html, "pickup:9") {
		t.Errorf("html = %s", html)
	}
	// Host failure leaves the page alone.
	h = newCoHost(t, cl("p2", "", 1))
	h.zones = "bad"
	if out := runFilter(t, checkoutIn(nil)); len(out.Blocks) != 0 {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

func TestPageCheckoutMessage(t *testing.T) {
	newCoHost(t, cl("p1", "moss", 1))
	checkout := func(msg string) (sdk.PageContext, string) {
		p := checkoutIn(nil)
		if msg != "" {
			p.Cookies["msg"] = msg
		}
		out := runFilter(t, p)
		return out, renderSection(t, "cart_checkout", out.Blocks[0].Content)
	}
	out, html := checkout("ticks")
	if !strings.Contains(html, "Please tick the boxes to continue.") || len(out.SetCookies) != 1 || out.SetCookies[0].Name != "msg" {
		t.Errorf("html = %s, cookies = %+v", html, out.SetCookies)
	}
	wantAll(t, html, `<p class="cart-notice" id="cart-error" role="alert" tabindex="-1" autofocus>`)
	// One confirm box plus the terms box.
	if n := strings.Count(html, `aria-invalid="true" aria-describedby="cart-error"`); n != 2 {
		t.Errorf("marked boxes = %d, want 2", n)
	}
	for _, name := range []string{"confirm_0", "terms"} {
		if !strings.Contains(html, `name="`+name+`" value="1" aria-invalid="true"`) {
			t.Errorf("box %s is not marked invalid", name)
		}
	}
	// Another refusal is announced but marks no box.
	_, html = checkout("method")
	wantAll(t, html, `role="alert"`, "Please choose how to receive your order.")
	if strings.Contains(html, "aria-invalid") {
		t.Errorf("a method refusal marks a box: %s", html)
	}
	// No message: no alert and no marked box.
	_, html = checkout("")
	if strings.Contains(html, "role=") || strings.Contains(html, "aria-invalid") {
		t.Errorf("a plain render has an alert or a marked box: %s", html)
	}
}

func payIn(token string) sdk.PageContext {
	return checkoutIn(map[string]string{"step": "pay", "t": token})
}

func TestPagePayOpen(t *testing.T) {
	h := newCoHost(t)
	noStripe(t, h)
	h.order = strings.Replace(coOrder("pending", "held", "2027-01-01T12:31:00Z", 1), `"stripe_session_id":"cs_old"`, `"stripe_session_id":"cs_old","stripe_session_url":"https://checkout.stripe.com/c/pay/cs_old"`, 1)
	html := renderSection(t, "cart_pay", runFilter(t, payIn(testToken)).Blocks[0].Content)
	for _, want := range []string{"Review and pay · step 2 of 2", "Item p1, Moss × 1</dt><dd>£14.00", "Tracked 48</dt><dd>£3.95", "Total</dt><dd>£17.95",
		"held for you for another 31 minutes.", `<a class="cart-button" href="https://checkout.stripe.com/c/pay/cs_old" rel="noopener">Pay £17.95 with Stripe</a>`,
		"Card details are entered on Stripe's page and never reach this site.", `<a href="/checkout">Change delivery</a>`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "/p/cart/pay") || strings.Contains(html, "cart-testmode") == false {
		t.Errorf("open pay step = %s", html)
	}
	golden(t, "cart_pay_open", html)
}

func TestPagePayRestart(t *testing.T) {
	h := newCoHost(t)
	noStripe(t, h)
	for name, order := range map[string]string{
		"lapsed":    coOrder("expired", "released", "2026-12-31T12:00:00Z", 1),
		"bad url":   strings.Replace(coOrder("pending", "held", "2027-01-01T12:31:00Z", 1), `"stripe_session_id":"cs_old"`, `"stripe_session_url":"https://evil.example/x"`, 1),
		"held past": coOrder("pending", "held", "2027-01-01T11:59:00Z", 1),
	} {
		h.order = order
		html := renderSection(t, "cart_pay", runFilter(t, payIn(testToken)).Blocks[0].Content)
		if !strings.Contains(html, `action="/p/cart/pay"`) || !strings.Contains(html, `name="t" value="`+testToken+`"`) || strings.Contains(html, "Pay £") || strings.Contains(html, "evil") {
			t.Errorf("%s: html = %s", name, html)
		}
		if name == "lapsed" {
			golden(t, "cart_pay_restart", html)
		}
	}
}

// The losing double submit lands here before the winner stored its session URL:
// the hold is live, so it must not read as ended nor offer a restart.
func TestPagePayPreparing(t *testing.T) {
	h := newCoHost(t)
	noStripe(t, h)
	h.order = coOrder("pending", "held", "2027-01-01T12:31:00Z", 1)
	html := renderSection(t, "cart_pay", runFilter(t, payIn(testToken)).Blocks[0].Content)
	if !strings.Contains(html, "Preparing payment, refresh in a moment.") || strings.Contains(html, "has ended") ||
		strings.Contains(html, "/p/cart/pay") || strings.Contains(html, "Pay £") {
		t.Errorf("preparing = %s", html)
	}
}

func TestPagePayOtherOrders(t *testing.T) {
	h := newCoHost(t)
	noStripe(t, h)
	h.order = "null"
	out := runFilter(t, payIn(testToken))
	if out.Blocks[0].Type != "cart_notice" {
		t.Errorf("unknown token block = %s", out.Blocks[0].Type)
	}
	h.calls = nil
	for _, tok := range []string{"", "zz", "../x"} {
		if out := runFilter(t, payIn(tok)); out.Blocks[0].Type != "cart_notice" {
			t.Errorf("%q block = %s", tok, out.Blocks[0].Type)
		}
	}
	if h.called(sqlOrderByToken) {
		t.Error("a garbled token reached the database")
	}
	h.order = coOrder("paid", "sold", "2026-12-31T12:00:00Z", 1)
	html := renderSection(t, "cart_pay", runFilter(t, payIn(testToken)).Blocks[0].Content)
	if !strings.Contains(html, `href="/order?t=`+testToken+`"`) || strings.Contains(html, "Pay £") {
		t.Errorf("paid order = %s", html)
	}
}

func TestPageCheckoutLocalRates(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	noStripe(t, h)
	h.zones = "[" + localZone + "]"
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	for _, want := range []string{"Local delivery from £10.00", `value="rate:3:t48" checked>`, `value="rate:3:wt">`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "rate:3:loc") || strings.Contains(html, `name="postcode"`) {
		t.Errorf("a local rate below its minimum is offered: %s", html)
	}

	h = newCoHost(t, cl("p2", "", 2))
	noStripe(t, h)
	h.zones = "[" + localZone + "]"
	html = renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	for _, want := range []string{`value="rate:3:loc"> Local · £3.00 <span>Postcodes LS1, LS2 only</span>`, `<input class="cart-postcode" name="postcode"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "Local delivery from") {
		t.Error("the hint shows although the rate is offered")
	}
	// the postcode field follows the local rate, the last one with postcodes
	if strings.Index(html, `name="postcode"`) < strings.Index(html, "rate:3:loc") || strings.Index(html, `name="postcode"`) > strings.Index(html, "rate:3:wt") {
		t.Errorf("postcode field is misplaced: %s", html)
	}
}

func TestPageCheckoutWeightRate(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 2))
	noStripe(t, h)
	h.zones = "[" + localZone + "]"
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	if !strings.Contains(html, "By weight · £6.00") {
		t.Errorf("weight rate not priced from the lines: %s", html)
	}
}

func TestPageCheckoutTableTaxText(t *testing.T) {
	const rows = `[{"country":"GB","region":"","class":"standard","rate_bp":2000,"shipping_taxed":true}]`
	for _, c := range []struct{ settings, want string }{
		{`"prices_include_tax":false`, "Items £29.00 · Delivery £3.95 · Tax £6.59 · Total £39.54"},
		{`"prices_include_tax":true`, "Items £29.00 · Delivery £3.95 · Total £32.95 (incl. VAT £5.49)"},
	} {
		h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
		noStripe(t, h)
		h.taxRows = rows
		h.settings = `{"currency":"GBP","tax_mode":"table",` + c.settings + `,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
		html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
		if !strings.Contains(html, c.want) {
			t.Errorf("html lacks %q: %s", c.want, html)
		}
	}
}

func TestPageCheckoutTableTaxReadFailureLeavesTaxOut(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 2))
	noStripe(t, h)
	h.settings = `{"currency":"GBP","tax_mode":"table","prices_include_tax":false,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlTaxRates {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
		}
		return inner(c)
	}
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	if !strings.Contains(html, "Items £15.00 · Delivery £3.95 · Total £18.95") || strings.Contains(html, "Tax") {
		t.Errorf("html = %s", html)
	}
}

func TestPageCheckoutTableTaxFollowsRegion(t *testing.T) {
	const rows = `[{"country":"US","region":"","class":"standard","rate_bp":0,"shipping_taxed":false},` +
		`{"country":"US","region":"CA","class":"standard","rate_bp":1000,"shipping_taxed":false}]`
	oneRegion := strings.Replace(usZone, `,{"kind":"subdivision","code":"US-TX","mode":"include"}`, "", 1)
	for _, c := range []struct{ name, zone, settings, want, not string }{
		{"two regions, exclusive", usZone, `"prices_include_tax":false`, "Items £7.50 · Delivery £15.00 · Tax and total calculated once you choose a region", "Total £"},
		{"two regions, inclusive", usZone, `"prices_include_tax":true`, "Total £22.50 · Tax depends on the region", "incl. VAT"},
		{"one region", oneRegion, `"prices_include_tax":false`, "Items £7.50 · Delivery £15.00 · Tax £0.75 · Total £23.25", "once you choose"},
	} {
		h := newCoHost(t, cl("p2", "", 1))
		noStripe(t, h)
		h.country = "US"
		h.zones = "[" + c.zone + "]"
		h.taxRows = rows
		h.settings = `{"currency":"GBP","tax_mode":"table",` + c.settings + `,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
		html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
		if !strings.Contains(html, c.want) || strings.Contains(html, c.not) {
			t.Errorf("%s: html = %s", c.name, html)
		}
	}
}

func TestPageCheckoutHintOnlyForLocalRates(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	noStripe(t, h)
	h.zones = `[{"id":3,"name":"UK","countries":["GB"],"rates":[` +
		`{"key":"t48","name":"Tracked 48","amount":395},` +
		`{"key":"prem","name":"Premium","amount":900,"min_order":5000}],"regions":[]}]`
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	if strings.Contains(html, "Local delivery from") || !strings.Contains(html, "rate:3:t48") {
		t.Errorf("a non-local rate gives the local hint: %s", html)
	}
}

// A code shows in the totals line, the email field is empty (the address is
// never echoed) and free shipping reads "free" on the rate.
func TestPageCheckoutDiscountGolden(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	noStripe(t, h)
	withDiscounts(h, "save10", saveCode)
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	for _, want := range []string{"Items £29.00 · SAVE10 -£2.90 · Delivery £3.95 · Total £30.05", `<input type="email" name="email" maxlength="254" autocomplete="email" required>`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	golden(t, "cart_checkout_discount", html)

	withDiscounts(h, "freeship", shipCode)
	html = renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	if !strings.Contains(html, "Tracked 48 · free") || !strings.Contains(html, "Free delivery (FREESHIP) · Total £29.00") {
		t.Errorf("free shipping html = %s", html)
	}
}

// A cart of downloads alone has no delivery choice, only the consent tick
// when the right of withdrawal applies.
func TestPageCheckoutDigitalOnly(t *testing.T) {
	h := digitalHost(t, `"shop_country":"DE","withdrawal":"auto",`, cl("p2", "", 1))
	noStripe(t, h)
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	for _, want := range []string{
		"Nothing to deliver: download after payment.", `name="consent_digital" value="1"> Start my download now. I understand I lose my 14-day right to withdraw once the download starts.`,
		"Items £7.50 · Total £7.50", `name="do" value="pay"`, `type="email" name="email"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	for _, not := range []string{`name="method"`, `name="country"`, "Delivery £"} {
		if strings.Contains(html, not) {
			t.Errorf("html holds %q", not)
		}
	}
	golden(t, "cart_checkout_digital", html)
}

func TestPageCheckoutConsentOnlyWhereWithdrawalApplies(t *testing.T) {
	h := digitalHost(t, `"shop_country":"US","withdrawal":"auto",`, cl("p2", "", 1))
	noStripe(t, h)
	html := renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	if strings.Contains(html, "consent_digital") || !strings.Contains(html, "Nothing to deliver") {
		t.Errorf("html = %s", html)
	}
	h = digitalHost(t, `"shop_country":"DE","withdrawal":"auto",`, cl("p1", "moss", 1), cl("p2", "", 1))
	noStripe(t, h)
	html = renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
	if !strings.Contains(html, "consent_digital") || !strings.Contains(html, `name="method"`) || strings.Contains(html, "Nothing to deliver") {
		t.Errorf("mixed html = %s", html)
	}
}

func TestPageCheckoutReviewAndNewsTicks(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	noStripe(t, h)
	h.settings = `{"currency":"GBP","review_requests":"opt_in","newsletter_tick":true,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	out := runFilter(t, checkoutIn(nil))
	html := renderSection(t, "cart_checkout", out.Blocks[0].Content)
	for _, want := range []string{
		`<label class="cart-review"><input type="checkbox" name="review" value="1"> Email me once to ask for a review</label>`,
		`<label class="cart-news"><input type="checkbox" name="news" value="1"> Send me the newsletter</label>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	for _, bad := range []string{`name="review" value="1" checked`, `name="news" value="1" checked`, `name="review" value="1" required`, `name="news" value="1" required`} {
		if strings.Contains(html, bad) {
			t.Errorf("tick is not optional and unticked: %s", bad)
		}
	}
}

// A signed-in member with a verified address sees it read-only; a guest page is unchanged.
func TestPageCheckoutAccountEmail(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	noStripe(t, h)
	h.visitor = member("sub-1", "member@example.com", "members")
	out := runFilter(t, checkoutIn(nil))
	html := renderSection(t, "cart_checkout", out.Blocks[0].Content)
	wantAll(t, html, `<input type="email" name="email" value="member@example.com" maxlength="254" readonly> <span>(from your account)</span>`)
	if strings.Contains(html, `autocomplete="email"`) {
		t.Error("the account email field is still the guest field")
	}
	golden(t, "cart_checkout_account", html)

	// a member without a shared address, or no provider: the guest field
	for name, v := range map[string]func() (string, error){
		"no email": member("sub-1", "", "members"),
		"guest":    nil,
	} {
		h.visitor = v
		html = renderSection(t, "cart_checkout", runFilter(t, checkoutIn(nil)).Blocks[0].Content)
		if !strings.Contains(html, `<label class="cart-email">Email <input type="email" name="email" maxlength="254" autocomplete="email" required></label>`) {
			t.Errorf("%s: guest email field changed", name)
		}
	}
}
