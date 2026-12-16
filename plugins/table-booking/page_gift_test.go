package main

import (
	"strings"
	"testing"
	"time"
)

// giftPageHost is a flow host whose card lookup answers card (JSON, or null)
// and whose experience list is empty.
func giftPageHost(t *testing.T, card string) *flowHost {
	t.Helper()
	h := newFlowHost(t, nil)
	h.settings = `{"timezone":"Europe/Lisbon","venue_name":"Osteria Marea","giftcard_terms":"One card, one use."}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT jsonb_build_object('id', id, 'kind', kind, 'state', state"):
			return card, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE(jsonb_agg(code ORDER BY name)"):
			return `[]`, nil
		}
		return inner(c)
	}
	return h
}

const tok32 = "0123456789abcdef0123456789abcdef"

func pendingCard() string {
	return `{"id":4,"kind":"money","state":"pending","amount":5000,"currency":"EUR","experience":"","party":0,"prefix":"GC","recipient":"Rui Costa",
 "send_at":"2027-01-10T08:00:00Z","sent_at":null,"valid_until":null,"checkout_url":"https://checkout.stripe.com/c/pay/cs_test_1"}`
}

func TestGiftBuyContent(t *testing.T) {
	giftPageHost(t, "null")
	out, err := pageFilter(pageIn("/gift-cards", map[string]string{"step": "busy"}))
	if err != nil {
		t.Fatal(err)
	}
	b := placed(t, out, "tb_gift_buy")
	if b.Content["venue"] != "Osteria Marea" || b.Content["message"] != giftStepText["busy"] || b.Content["terms"] != "One card, one use." || b.Content["ft"] == "" {
		t.Errorf("content %v", b.Content)
	}
	html := renderSection(t, "tb_gift_buy", b.Content)
	assertFlowMarkup(t, "tb_gift_buy", html)
	for _, want := range []string{`name="preset" value="2500"`, `name="preset" value="10000"`, `€25`, `name="preset" value="other"`, `action="/p/table-booking/gift-cards/buy"`,
		`name="buyer_email"`, `name="send_on"`, "Valid for 5 years", "One card, one use."} {
		if !strings.Contains(html, want) {
			t.Errorf("buy page lacks %q", want)
		}
	}
	if strings.Contains(html, `value="experience"`) {
		t.Error("an experience choice without experiences")
	}
	// An unknown step is never echoed.
	out, _ = pageFilter(pageIn("/gift-cards", map[string]string{"step": "<b>x"}))
	if m := placed(t, out, "tb_gift_buy").Content["message"]; m != "" {
		t.Errorf("message %q", m)
	}
}

func TestGiftBuyPayStepLinkNoReferrer(t *testing.T) {
	giftPageHost(t, pendingCard())
	out, _ := pageFilter(pageIn("/gift-cards", map[string]string{"step": "pay", "t": tok32}))
	html := renderSection(t, "tb_gift_buy", placed(t, out, "tb_gift_buy").Content)
	assertFlowMarkup(t, "tb_gift_buy", html)
	if !strings.Contains(html, `<a class="tb-btn" href="https://checkout.stripe.com/c/pay/cs_test_1" rel="noreferrer">Pay €50</a>`) || !strings.Contains(html, "Rui") {
		t.Errorf("pay step: %s", markup(html))
	}
	if strings.Contains(html, "Costa") {
		t.Error("the pay step shows more than the recipient's first name")
	}
	// A foreign checkout address is never linked.
	giftPageHost(t, strings.Replace(pendingCard(), "https://checkout.stripe.com", "https://evil.example", 1))
	out, _ = pageFilter(pageIn("/gift-cards", map[string]string{"step": "pay", "t": tok32}))
	if strings.Contains(renderSection(t, "tb_gift_buy", placed(t, out, "tb_gift_buy").Content), "evil.example") {
		t.Error("a foreign checkout address was linked")
	}
}

func TestGiftPagesUnknownTokenNotice(t *testing.T) {
	giftPageHost(t, "null")
	for _, path := range []string{"/gift-cards", "/gift-cards/thanks"} {
		for _, tok := range []string{tok32, "short", ""} {
			q := map[string]string{"t": tok}
			if path == "/gift-cards" {
				q["step"] = "pay"
			}
			if path == "/gift-cards/thanks" && tok == "" {
				continue
			}
			out, _ := pageFilter(pageIn(path, q))
			if b := out.Blocks[1]; b.Type != "tb_notice" || b.Content["title"] != "This gift card link is not valid" {
				t.Errorf("%s t=%q: %+v", path, tok, b)
			}
		}
	}
}

func TestGiftThanksStates(t *testing.T) {
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	active := func(sendAt, sentAt string) string {
		return strings.Replace(strings.Replace(strings.Replace(pendingCard(), `"state":"pending"`, `"state":"active"`, 1),
			`"send_at":"2027-01-10T08:00:00Z"`, `"send_at":"`+sendAt+`"`, 1), `"sent_at":null`, `"sent_at":`+sentAt, 1)
	}
	cases := []struct{ card, want, link string }{
		{pendingCard(), "appears in a minute", "reload_href"},
		{active("2027-01-22T08:00:00Z", "null"), "Sends to Rui on Fri 22 Jan at 08:00", "card_href"},
		{active("2027-01-09T08:00:00Z", `"2027-01-09T08:01:00Z"`), "was sent to Rui", "card_href"},
		{active("2027-01-09T08:00:00Z", "null"), "within a few minutes", "card_href"},
	}
	for _, c := range cases {
		giftPageHost(t, c.card)
		out, _ := pageFilter(pageIn("/gift-cards/thanks", map[string]string{"t": tok32}))
		b := placed(t, out, "tb_gift_thanks")
		text, _ := b.Content["text"].(string)
		if !strings.Contains(text, c.want) || b.Content[c.link] == nil {
			t.Errorf("%s: text %q, %s %v", c.want, text, c.link, b.Content[c.link])
		}
		assertFlowMarkup(t, "tb_gift_thanks", renderSection(t, "tb_gift_thanks", b.Content))
	}
	giftPageHost(t, strings.Replace(pendingCard(), `"state":"pending"`, `"state":"void"`, 1))
	out, _ := pageFilter(pageIn("/gift-cards/thanks", map[string]string{"t": tok32}))
	if out.Blocks[1].Type != "tb_notice" {
		t.Error("a void card has a thanks page")
	}
}
