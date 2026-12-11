package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPGPagePayDeposit(t *testing.T) {
	e, _, tok, _ := depositSalon(t)
	e.settings = withKeys(`{"timezone":"Europe/London"}`)
	b := renderPath(t, pathDetails, map[string]string{"t": tok})
	c := b.Content
	if b.Type != "sbk_pay" || c["title"] != "Secure your booking" || c["deposit_label"] != "Deposit (25%)" || c["to_pay"] != "20 EUR" || c["to_pay_now"] != "20 EUR" ||
		c["policy"] != "You can move or cancel free until Wed 13 Jan, 10:00. After that the deposit is kept." ||
		c["button"] != "Pay deposit" || c["button_hint"] != "You enter your card on Stripe's page." || c["agree_label"] != "I agree to the cancellation policy" || c["pay_href"] != nil || c["action"] != routePrefix+routePay {
		t.Fatalf("pay content = %s", contentJSON(b))
	}
	if !strings.Contains(c["summary"].(string), "80 EUR in total.") {
		t.Errorf("summary = %v", c["summary"])
	}
	html := renderFlow(t, "sbk_pay", c)
	for _, want := range []string{`name="agree" value="1" required`, `<button type="submit">Pay deposit</button>`, `name="t" value="` + tok + `"`,
		"Deposit (25%): <strong>20 EUR</strong>", "To pay now: <strong>20 EUR</strong>", "After that the deposit is kept.", `<p class="sbk-hint">You enter your card on Stripe&#39;s page.</p>`, "Secure your booking <small>3 of 3</small>"} {
		if !strings.Contains(html, want) {
			t.Errorf("pay html lacks %q:\n%s", want, html)
		}
	}
	if g := renderPath(t, pathDetails, map[string]string{"t": tok, "step": "agree"}); g.Content["problem"] != "Please tick the box to agree." {
		t.Errorf("agree message = %v", g.Content["problem"])
	}
}

func TestPGPagePayShowsTheCheckoutLink(t *testing.T) {
	e, _, tok, _ := depositSalon(t)
	if code, _ := postPay(t, url.Values{"t": {tok}, "agree": {"1"}}); code != 303 {
		t.Fatal(code)
	}
	b := renderPath(t, pathDetails, map[string]string{"t": tok})
	if b.Type != "sbk_pay" || b.Content["pay_href"] != "https://checkout.stripe.com/c/pay/cs_test_fake1" {
		t.Fatalf("content = %s", contentJSON(b))
	}
	html := renderFlow(t, "sbk_pay", b.Content)
	if !strings.Contains(html, `<a href="https://checkout.stripe.com/c/pay/cs_test_fake1">Continue to Stripe&#39;s secure page</a>`) || strings.Contains(html, `action="`+routePrefix+routePay+`"`) {
		t.Errorf("link html:\n%s", html)
	}
	// A stored address that is not a Checkout page is never rendered.
	seed(t, e, `UPDATE sbk_payments SET checkout_url = 'https://evil.example.test/x'`)
	if b := renderPath(t, pathDetails, map[string]string{"t": tok}); b.Content["pay_href"] != nil {
		t.Errorf("foreign link rendered: %s", contentJSON(b))
	}
	// An expired session shows the form again.
	seed(t, e, `UPDATE sbk_payments SET checkout_url = 'https://checkout.stripe.com/c/x', session_expires_at = now() - interval '1 minute'`)
	if b := renderPath(t, pathDetails, map[string]string{"t": tok}); b.Content["pay_href"] != nil {
		t.Errorf("lapsed link rendered: %s", contentJSON(b))
	}
}

func TestPGPagePayCard(t *testing.T) {
	e := holdSalon(t)
	withFakeStripe(t, e)
	tok, _ := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	b := renderPath(t, pathDetails, map[string]string{"t": tok})
	c := b.Content
	if b.Type != "sbk_pay" || c["card_text"] != "We save your card with Stripe. Nothing is charged now." ||
		c["fee_text"] != "If you miss the visit without cancelling, a 30 EUR no-show fee is charged." || c["button"] != "Save card and book" ||
		c["agree_label"] != "I agree" || c["to_pay"] != nil || c["policy"] != nil {
		t.Fatalf("card content = %s", contentJSON(b))
	}
	html := renderFlow(t, "sbk_pay", c)
	if !strings.Contains(html, "no-show fee is charged.") || !strings.Contains(html, `<button type="submit">Save card and book</button>`) {
		t.Errorf("card html:\n%s", html)
	}
}

func TestPGPageConfirmedConfirmingNote(t *testing.T) {
	e, _, tok, id := depositSalon(t)
	postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	var s struct{ S string }
	if err := dbJSON(`SELECT jsonb_build_object('s', secret) FROM sbk_bookings WHERE id = $1`, &s, id); err != nil {
		t.Fatal(err)
	}
	ct := signCode(mustKey(t), kindBooking, s.S)
	b := renderPath(t, pathConfirmed, map[string]string{"t": ct})
	if b.Type != "sbk_confirmed" || b.Content["confirming"] != "We are confirming your payment. Refresh this page in a moment." ||
		b.Content["refresh_href"] != pathConfirmed+"?t="+url.QueryEscape(ct) {
		t.Fatalf("content = %s", contentJSON(b))
	}
	html := renderFlow(t, "sbk_confirmed", b.Content)
	if !strings.Contains(html, "Confirming your booking") || !strings.Contains(html, "Refresh this page") || strings.Contains(html, "Add to calendar") {
		t.Errorf("confirming html:\n%s", html)
	}
	// With no payment row yet the held booking shows nothing.
	seed(t, e, `DELETE FROM sbk_payments`)
	if b := renderPath(t, pathConfirmed, map[string]string{"t": ct}); b.Type != "sbk_notice" {
		t.Errorf("a held booking with no payment rendered %s", b.Type)
	}
}

// The mockup's words: a visit on Fri 11 Dec 2026 at 11:15 and a 48 hour window
// is free until Wed 9 Dec, 11:15.
func TestPayPolicyWords(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/London")
	set := defaultSettings()
	set.Loc = loc
	start := time.Date(2026, 12, 11, 11, 15, 0, 0, time.UTC)
	if got := "You can move or cancel free until " + whenText(freeUntil(start, set), loc) + ". After that the deposit is kept."; got !=
		"You can move or cancel free until Wed 9 Dec, 11:15. After that the deposit is kept." {
		t.Errorf("policy = %q", got)
	}
}

func TestFlowStepsPaidLabels(t *testing.T) {
	got := flowSteps(3, true)
	if got[2]["label"] != "Secure your booking" || got[2]["of"] != "3 of 3" || got[2]["current"] != true || got[0]["label"] != "Book" || got[1]["label"] != "Your details" {
		t.Errorf("paid steps = %v", got)
	}
	for _, s := range flowSteps(0, true) {
		if s["current"] == true {
			t.Error("step 0 marks a current step")
		}
	}
	if flowSteps(3, false)[2]["label"] != "You're booked" {
		t.Error("the unpaid label changed")
	}
}

// A visit inside the cancellation window has no free cancellation left: the
// page must not name a date in the past.
func TestPGPagePayDepositPastCutoff(t *testing.T) {
	e, _, tok, _ := depositSalon(t)
	e.settings = withKeys(`{"timezone":"Europe/London"}`)
	orig := catalogNow
	t.Cleanup(func() { catalogNow = orig })
	catalogNow = func() time.Time { return time.Date(2027, 1, 14, 12, 0, 0, 0, time.UTC) } // after Wed 13 Jan, 10:00
	c := renderPath(t, pathDetails, map[string]string{"t": tok}).Content
	if want := "Free cancellation has passed. The deposit is kept if you cancel this visit."; c["policy"] != want {
		t.Errorf("policy = %v, want %q", c["policy"], want)
	}
}
