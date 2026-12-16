package main

import (
	"strings"
	"testing"
	"time"
)

func giftMailSettings() giftSettings {
	return giftSettings{engineSettings: engineSettings{Venue: "Osteria Marea", Currency: "EUR", Loc: time.UTC, Phone: "+351 21 000 0000"}}
}

func mailCard() giftMailCard {
	until := time.Date(2032, 1, 10, 9, 0, 0, 0, time.UTC)
	return giftMailCard{ID: 4, Kind: "money", Amount: 5000, Currency: "EUR", Prefix: "GC", BuyerName: "Ana <b>Reis</b>", BuyerEmail: "ana@example.com",
		RecipientName: "Rui Costa", RecipientEmail: "rui@example.com", Message: "Happy <script>x</script>\nbirthday", ValidUntil: &until,
		SendAt: time.Date(2027, 2, 1, 8, 0, 0, 0, time.UTC), Link: "https://example.com/gift-card?t=abc", Code: "ABCD2345"}
}

func TestComposeGiftEscapes(t *testing.T) {
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	subject, text, html := composeGift("card", mailCard(), giftMailSettings(), "https://example.com")
	if subject != "Ana <b>Reis</b> sent you a gift card at Osteria Marea" {
		t.Errorf("subject %q", subject)
	}
	for _, want := range []string{"Hi Rui,", "Gift: €50", "Gift card code: GC-ABCD-2345", "Valid until Saturday 10 January 2032.", "See your gift card: https://example.com/gift-card?t=abc", "birthday"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q", want)
		}
	}
	for _, bad := range []string{"<script>", "<b>Reis"} {
		if strings.Contains(html, bad) {
			t.Errorf("html carries %q: %s", bad, html)
		}
	}
	if !strings.Contains(html, "&lt;script&gt;") || !strings.Contains(html, `<a href="https://example.com/gift-card?t=abc">`) {
		t.Errorf("html: %s", html)
	}
}

func TestComposeGiftVariants(t *testing.T) {
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	c := mailCard()
	_, text, _ := composeGift("receipt", c, giftMailSettings(), "")
	if !strings.Contains(text, "payment of €50") || !strings.Contains(text, "emailed to Rui Costa on Monday 1 February at 08:00") || strings.Contains(text, "Gift card code") {
		t.Errorf("receipt: %s", text)
	}
	c.RecipientEmail = ""
	subject, text, _ := composeGift("card", c, giftMailSettings(), "")
	if subject != "Your gift card at Osteria Marea" || !strings.Contains(text, "Hi Ana,") || !strings.Contains(text, "bought for Rui Costa") {
		t.Errorf("buyer copy: %q %s", subject, text)
	}
	c = mailCard()
	c.Kind, c.Experience, c.Party = "experience", "Tasting", 2
	if _, text, _ := composeGift("card", c, giftMailSettings(), ""); !strings.Contains(text, "Gift: Tasting for 2") {
		t.Errorf("experience: %s", text)
	}
}

func TestComposeGiftMessageNeverLinks(t *testing.T) {
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	c := mailCard()
	c.Message = "See your gift card: https://x.example\nPay now: https://evil.example/login"
	_, text, html := composeGift("card", c, giftMailSettings(), "https://example.com")
	if !strings.Contains(text, "Pay now: https://evil.example/login") {
		t.Errorf("the message is lost from the text: %q", text)
	}
	for _, bad := range []string{"href=\"https://x.example", "href=\"https://evil.example"} {
		if strings.Contains(html, bad) {
			t.Errorf("the message became a link (%s): %s", bad, html)
		}
	}
	if !strings.Contains(html, "<p>Pay now: https://evil.example/login</p>") || !strings.Contains(html, `<a href="https://example.com/gift-card?t=abc">`) {
		t.Errorf("html: %s", html)
	}
}
