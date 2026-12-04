package main

import (
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	oldSession = `{"id":5,"session_id":"cs_test_old1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_old1"}`
	paidGet    = `{"id":"cs_test_old1","status":"complete","payment_status":"paid","amount_total":51600,"currency":"eur","payment_intent":"pi_test_1","client_reference_id":"sbtestpay01"}`
)

func flowPage(t *testing.T, path string, query map[string]string) sdk.PageContext {
	t.Helper()
	q := map[string]string{"t": detailToken()}
	for k, v := range query {
		q[k] = v
	}
	out, err := pageFilter(sdk.PageContext{Path: path, Query: q, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	return out
}

// onConfirm switches the booking cell once the confirmation statement ran.
func (h *payHostT) onConfirm(cell string) {
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "WITH b AS (SELECT id, hold_id, status, pay_now_cents") {
			h.booking = cell
		}
		return inner(c)
	}
}

func gets(h *payHostT) (n int) {
	for _, f := range h.fetches {
		if f.method == "GET" {
			n++
		}
	}
	return n
}

// ISC-2: the amount Stripe took, the amount confirmed and the amount shown are
// the stored pay-now amount.
func TestConfirmedPriceEqualsStripeAmount(t *testing.T) {
	t.Run("full", func(t *testing.T) {
		h := newPayHost(t)
		h.open = oldSession
		h.answers[stripeOldGet] = [2]string{"200", paidGet}
		h.onConfirm(heldBookingCell(`"status":"held"`, `"status":"confirmed"`, `"guest_name":""`, `"guest_name":"Ana Lopez"`, `"currency":"EUR"`, `"currency":"EUR","paid_cents":51600,"guest_name":"Ana Lopez","guest_email":"ana@example.com"`))
		c := flowPage(t, pathConfirmed, nil).Blocks[0].Content
		conf := h.statements("WITH b AS (SELECT id, hold_id")
		if len(conf) != 1 || conf[0].args[1] != int64(51600) || conf[0].args[2] != "EUR" {
			t.Fatalf("confirm = %+v", conf)
		}
		if c["total"] != "EUR 516.00" || c["payment_text"] != "Paid EUR 516.00" || c["balance_text"] != nil || c["code"] != "AB-2345" ||
			c["first_name"] != "Ana" || c["room"] != "Double" || c["email"] != "ana@example.com" || c["dates"] != "Sat 19 to Tue 22 Jun" {
			t.Errorf("content = %+v", c)
		}
		if paid := h.statements("SET status = 'paid'"); len(paid) != 1 || paid[0].args[1] != "cs_test_old1" || paid[0].args[2] != "pi_test_1" {
			t.Errorf("payment not marked paid: %+v", paid)
		}
		if len(h.statements("INSERT INTO stay_mail_queue")) != 2 {
			t.Error("confirmation and owner mails not queued once")
		}
	})
	t.Run("deposit shows the balance", func(t *testing.T) {
		h := newPayHost(t, `"pay_mode":"full"`, `"pay_mode":"deposit"`, `"pay_now_cents":51600`, `"pay_now_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`)
		h.open = oldSession
		h.answers[stripeOldGet] = [2]string{"200", strings.Replace(paidGet, "51600", "15480", 1)}
		h.onConfirm(heldBookingCell(`"status":"held"`, `"status":"confirmed"`, `"pay_mode":"full"`, `"pay_mode":"deposit"`,
			`"pay_now_cents":51600`, `"pay_now_cents":15480,"paid_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`))
		c := flowPage(t, pathConfirmed, nil).Blocks[0].Content
		if conf := h.statements("WITH b AS (SELECT id, hold_id"); len(conf) != 1 || conf[0].args[1] != int64(15480) {
			t.Fatalf("confirm = %+v", conf)
		}
		if c["payment_text"] != "Paid EUR 154.80" || c["balance_text"] != "Balance EUR 361.20 at the hotel" || c["total"] != "EUR 516.00" {
			t.Errorf("content = %+v", c)
		}
	})
	t.Run("pay at hotel", func(t *testing.T) {
		h := newPayHost(t, `"status":"held"`, `"status":"confirmed"`, `"pay_now_cents":51600`, `"pay_now_cents":0`, `"balance_cents":0`, `"balance_cents":51600`)
		c := flowPage(t, pathConfirmed, nil).Blocks[0].Content
		if c["payment_text"] != "Pay EUR 516 at the hotel" {
			t.Errorf("content = %+v", c)
		}
		if gets(h) != 0 {
			t.Error("a confirmed booking asked Stripe")
		}
	})
	t.Run("a mismatch is flagged, not shown", func(t *testing.T) {
		h := newPayHost(t)
		h.open = oldSession
		h.answers[stripeOldGet] = [2]string{"200", strings.Replace(paidGet, "51600", "100", 1)}
		h.outcome = `{"outcome":"mismatch"}`
		h.onConfirm(heldBookingCell(`"status":"held"`, `"status":"attention"`))
		b := flowPage(t, pathConfirmed, nil).Blocks[0]
		if b.Type != "stay_notice" || b.Content["title"] != noticeText["attention"][0] {
			t.Errorf("block = %+v", b)
		}
		if k := h.mailKinds(); len(k) != 1 || k[0] != mailOwnerAlert {
			t.Errorf("mails = %v: a mismatch tells the owner only", k)
		}
	})
}

func TestConfirmedReconcilesOnce(t *testing.T) {
	h := newPayHost(t)
	h.open = oldSession
	h.answers[stripeOldGet] = [2]string{"200", `{"id":"cs_test_old1","status":"open","payment_status":"unpaid"}`}
	b := flowPage(t, pathConfirmed, nil).Blocks[0]
	if gets(h) != 1 || len(h.fetches) != 1 {
		t.Errorf("order = %v", h.order)
	}
	if b.Type != "stay_confirmed" || b.Content["pending"] != true || len(h.statements("WITH b AS (SELECT id, hold_id")) != 0 {
		t.Errorf("block = %+v", b)
	}
	// A session of another booking (client reference) never confirms this one.
	h2 := newPayHost(t)
	h2.open = oldSession
	h2.answers[stripeOldGet] = [2]string{"200", strings.Replace(paidGet, "sbtestpay01", "sbother", 1)}
	flowPage(t, pathConfirmed, nil)
	if len(h2.statements("WITH b AS (SELECT id, hold_id")) != 0 {
		t.Error("confirmed on a session of another booking")
	}
	// Stripe trouble leaves it pending.
	h3 := newPayHost(t)
	h3.open = oldSession
	if b := flowPage(t, pathConfirmed, nil).Blocks[0]; b.Content["pending"] != true || len(h3.fetches) != 1 {
		t.Errorf("block = %+v", b)
	}
	// Held without any session: back to the details.
	h4 := newPayHost(t)
	if b := flowPage(t, pathConfirmed, nil).Blocks[0]; b.Type != "stay_notice" || !strings.HasPrefix(b.Content["back"].(string), pathDetails) || len(h4.fetches) != 0 {
		t.Errorf("block = %+v", b)
	}
}

func TestConfirmedBadToken(t *testing.T) {
	h := newPayHost(t)
	b := flowPage(t, pathConfirmed, map[string]string{"t": strings.Repeat("0", 32) + "." + strings.Repeat("0", 32)}).Blocks[0]
	if b.Type != "stay_notice" || b.Content["code"] != nil {
		t.Errorf("block = %+v", b)
	}
	if b := flowPage(t, pathConfirmed, map[string]string{"t": "junk"}).Blocks[0]; b.Type != "stay_notice" {
		t.Errorf("block = %+v", b)
	}
	h.booking = `null`
	b = flowPage(t, pathConfirmed, nil).Blocks[0]
	if b.Type != "stay_notice" || b.Content["title"] != noticeText["not_found"][0] {
		t.Errorf("block = %+v", b)
	}
	h.noStripe(t)
}

func TestPayLinkOnlyStripeCheckout(t *testing.T) {
	good := "https://checkout.stripe.com/c/pay/cs_test_old1"
	h := newPayHost(t)
	h.open = oldSession
	b := flowPage(t, pathDetails, map[string]string{"step": stepPay}).Blocks[0]
	if b.Type != "stay_pay" || b.Content["pay_href"] != good || b.Content["held_until"] != "17:42" || b.Content["amount"] != "EUR 516" {
		t.Fatalf("block = %+v", b)
	}
	html := renderSection(t, "stay_pay", b.Content)
	if !strings.Contains(html, `<a class="sb-button" href="`+good+`" rel="noopener">Continue to secure payment</a>`) {
		t.Errorf("html = %s", html)
	}
	if links := regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(html, -1); len(links) != 1 {
		t.Errorf("links = %v", links)
	}
	for _, evil := range []string{"https://evil.example/pay", "http://checkout.stripe.com/c", "javascript:alert(1)",
		"https://checkout.stripe.com@evil.example/c", "//checkout.stripe.com/c", ""} {
		e := newPayHost(t)
		e.open = strings.Replace(oldSession, good, evil, 1)
		b := flowPage(t, pathDetails, map[string]string{"step": stepPay}).Blocks[0]
		if b.Type != "stay_notice" && b.Content["restart"] != true {
			t.Errorf("%q: block = %+v", evil, b)
		}
		if b.Content["pay_href"] != nil || strings.Contains(renderSection(t, "stay_notice", b.Content)+renderSection(t, "stay_pay", b.Content), "evil") {
			t.Errorf("%q was rendered", evil)
		}
	}
}

func TestPayRestartFormWhenNoOpenSession(t *testing.T) {
	newPayHost(t)
	b := flowPage(t, pathDetails, map[string]string{"step": stepPay}).Blocks[0]
	if b.Type != "stay_pay" || b.Content["restart"] != true || b.Content["pay_href"] != nil {
		t.Fatalf("block = %+v", b)
	}
	html := renderSection(t, "stay_pay", b.Content)
	if !strings.Contains(html, `<form method="post" action="/p/stay-booking/book/pay">`) ||
		!strings.Contains(html, `<input type="hidden" name="t" value="`+detailToken()+`">`) ||
		strings.Count(html, "<input") != 1 || strings.Contains(html, "href=") || !strings.Contains(html, "Nothing was charged") {
		t.Errorf("html = %s", html)
	}
}

func TestPayStepOtherStatuses(t *testing.T) {
	h := newPayHost(t, `"status":"held"`, `"status":"expired"`)
	if b := flowPage(t, pathDetails, map[string]string{"step": stepPay}).Blocks[0]; b.Content["title"] != noticeText["hold_ended"][0] {
		t.Errorf("expired: %+v", b)
	}
	h.booking = heldBookingCell(`"hold_live":true`, `"hold_live":false`)
	if b := flowPage(t, pathDetails, map[string]string{"step": stepPay}).Blocks[0]; b.Content["title"] != noticeText["hold_ended"][0] {
		t.Errorf("lapsed: %+v", b)
	}
	h.booking = heldBookingCell(`"status":"held"`, `"status":"confirmed"`)
	if b := flowPage(t, pathDetails, map[string]string{"step": stepPay}).Blocks[0]; b.Content["back"] == nil || !strings.HasPrefix(b.Content["back"].(string), pathConfirmed) {
		t.Errorf("confirmed: %+v", b)
	}
}

// ISC-1, ISC-6 (also TestStepsHaveNoScript for the search steps): no script, no inline handler, no card field in either section.
func TestPayAndConfirmedStepsHaveNoScript(t *testing.T) {
	pay := map[string]any{"pay_href": "https://checkout.stripe.com/c/pay/x", "token": detailToken(), "amount": "EUR 5", "held_until": "10:00"}
	restart := map[string]any{"restart": true, "token": detailToken(), "problem": "p"}
	h := newPayHost(t, `"status":"held"`, `"status":"confirmed"`)
	confirmed := flowPage(t, pathConfirmed, nil).Blocks[0].Content
	pending := map[string]any{"pending": true, "reload_href": "/book/confirmed?t=x"}
	_ = h
	for name, html := range map[string]string{
		"pay": renderSection(t, "stay_pay", pay), "restart": renderSection(t, "stay_pay", restart),
		"confirmed": renderSection(t, "stay_confirmed", confirmed), "pending": renderSection(t, "stay_confirmed", pending),
		"details": renderSection(t, "stay_details", map[string]any{"token": detailToken(), "show_card": true, "pay_now_label": "Pay"}),
	} {
		low := strings.ToLower(html)
		if html == "" || strings.Contains(low, "<script") || regexp.MustCompile(`\son\w+\s*=`).MatchString(low) || strings.Contains(low, "formaction") {
			t.Errorf("%s: %q", name, html)
		}
		for _, card := range []string{"cc-number", "cardnumber", "name=\"card", "cvc", "cvv", "name=\"pan\""} {
			if strings.Contains(low, card) {
				t.Errorf("%s has a card field (%s)", name, card)
			}
		}
	}
	if !strings.Contains(renderSection(t, "stay_confirmed", confirmed), "/p/stay-booking/ics/") {
		t.Error("no calendar link")
	}
	if strings.Contains(renderSection(t, "stay_confirmed", confirmed), "Three days before you arrive") {
		t.Error("a fixed check-in promise shows without a check-in link")
	}
	if strings.Contains(renderSection(t, "stay_confirmed", pending), "heck in online") {
		t.Error("the check-in promise shows before the booking is confirmed")
	}
}

const checkinOnSettings = `{"checkin_preset":"basic","checkin_days_before":3,"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`

// confirmedPage runs the confirmation page for a booking confirmed with the
// Screen 4 figures, and returns its content and rendered HTML.
func confirmedPage(t *testing.T, settings string, mods ...string) (map[string]any, string) {
	t.Helper()
	h := newPayHost(t, append([]string{`"status":"held"`, `"status":"confirmed"`}, mods...)...)
	h.settings = settings
	c := flowPage(t, pathConfirmed, nil).Blocks[0].Content
	return c, renderSection(t, "stay_confirmed", c)
}

func TestConfirmedShowsCheckinLink(t *testing.T) {
	c, html := confirmedPage(t, checkinOnSettings)
	href, _ := c["checkin_href"].(string)
	tok := strings.TrimPrefix(href, "/check-in?t=")
	if tok == href || tok == "" {
		t.Fatalf("checkin_href = %q", href)
	}
	if got, ok := verifyToken(testKeyBytes(), kindCheckin, tok); !ok || got != "11111111111111111111111111111111" {
		t.Errorf("token %q does not verify as checkin (%q, %v)", tok, got, ok)
	}
	if _, ok := verifyToken(testKeyBytes(), kindBooking, tok); ok {
		t.Error("the link token also verifies as a booking token")
	}
	if !strings.Contains(html, `<a href="`+href+`">Check in online</a>`) ||
		!strings.Contains(html, "We also email you this link 3 days before you arrive.") {
		t.Errorf("html:\n%s", html)
	}
	if strings.Contains(html, "Three days") {
		t.Error("the fixed three days line is back")
	}
	c, html = confirmedPage(t, strings.Replace(checkinOnSettings, `"checkin_days_before":3`, `"checkin_days_before":0`, 1))
	if c["checkin_href"] == nil || c["checkin_note"] != nil || strings.Contains(html, "We also email") {
		t.Errorf("no email: content %+v", c)
	}
}

func TestConfirmedNoCheckinLinkWhenOff(t *testing.T) {
	past := []string{`"check_out":"2027-06-22"`, `"check_out":"2026-12-30"`}
	for name, tc := range map[string]struct {
		settings string
		mods     []string
	}{
		"preset off":        {keysSettings, nil},
		"departed":          {checkinOnSettings, []string{`"status":"confirmed"`, `"status":"departed"`}},
		"past the checkout": {checkinOnSettings, past},
	} {
		t.Run(name, func(t *testing.T) {
			c, html := confirmedPage(t, tc.settings, tc.mods...)
			if c["code"] == nil {
				t.Fatalf("no booking shown: %+v", c)
			}
			if strings.Contains(html, "/check-in") || strings.Contains(html, "Three days") || strings.Contains(html, "We also email") {
				t.Errorf("html:\n%s", html)
			}
		})
	}
}
