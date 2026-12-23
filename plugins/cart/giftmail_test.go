package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

var groupedCode = regexp.MustCompile(`[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){3}`)

// giftMailHost serves a minted card and records the hash and last four of
// every mint.
func giftMailHost(t *testing.T, card map[string]any) (*mailHostT, *[][]any) {
	t.Helper()
	h := newMailHost(t, orderJSON(map[string]any{"email": "sam@example.com"}))
	var mints [][]any
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlMintCard:
			if card == nil {
				return "null", nil
			}
			mints = append(mints, c.args)
			b, _ := json.Marshal(card)
			return string(b), nil
		case sqlGiftSentDone:
			return "null", nil
		}
		return inner(c)
	}
	return h, &mints
}

func TestGiftSentMailCarriesACodeThatMatchesTheStoredHash(t *testing.T) {
	card := map[string]any{"id": 9, "initial": 5000, "currency": "GBP", "to": "ann@example.com", "message": "Enjoy", "expires_at": "2028-01-01T12:00:00Z", "order_id": 7}
	_, mints := giftMailHost(t, card)
	m, ok, err := compose(mailGiftCardSent, 7, "9")
	if err != nil || !ok {
		t.Fatalf("compose = %v %v", ok, err)
	}
	code := groupedCode.FindString(m.Text)
	if len(code) != 19 || m.To != "ann@example.com" {
		t.Fatalf("code %q to %q in %q", code, m.To, m.Text)
	}
	norm, _ := normaliseGiftCode(code)
	if (*mints)[0][1] != giftHash(norm) || (*mints)[0][2] != giftLast4(norm) {
		t.Errorf("mint args = %v", (*mints)[0])
	}
	for _, want := range []string{"£50.00", "Enjoy", "Valid until 1 January 2028.", "Check the balance at /gift-card."} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, m.Text)
		}
	}
	if m.Subject != "A gift card from Sam Hill" || !strings.Contains(m.HTML, code) {
		t.Errorf("subject %q", m.Subject)
	}
	assertGuardWords(t, sqlMintCard)
	assertGuardWords(t, sqlGiftSentDone)

	// A retry mints another code: the first hash no longer matches the card.
	m2, _, _ := compose(mailGiftCardSent, 7, "9")
	code2 := groupedCode.FindString(m2.Text)
	norm2, _ := normaliseGiftCode(code2)
	if code2 == code || (*mints)[1][1] != giftHash(norm2) || (*mints)[1][1] == giftHash(norm) {
		t.Errorf("retry reused the code: %q %q", code, code2)
	}
}

func TestGiftSentMailGoesToTheBuyerWithoutARecipient(t *testing.T) {
	giftMailHost(t, map[string]any{"id": 9, "initial": 5000, "currency": "GBP", "to": "", "message": "", "expires_at": nil, "order_id": 7})
	m, ok, err := compose(mailGiftCardSent, 7, "9")
	if err != nil || !ok || m.To != "sam@example.com" || !strings.Contains(m.Text, "No expiry.") {
		t.Fatalf("mail = %+v %v %v", m, ok, err)
	}
	// A staff card (no order) without a recipient has nobody to go to.
	giftMailHost(t, map[string]any{"id": 9, "initial": 5000, "currency": "GBP", "to": "", "expires_at": nil, "order_id": nil})
	if _, ok, err := compose(mailGiftCardSent, 0, "9"); ok || err != nil {
		t.Errorf("ok = %v err = %v", ok, err)
	}
}

func TestGiftSentMailDropsACardThatCannotBeMinted(t *testing.T) {
	giftMailHost(t, nil)
	if _, ok, err := compose(mailGiftCardSent, 7, "9"); ok || err != nil {
		t.Errorf("ok = %v err = %v", ok, err)
	}
	for _, bad := range []string{"", "x", "0", "-3"} {
		if _, ok, _ := compose(mailGiftCardSent, 7, bad); ok {
			t.Errorf("detail %q composed", bad)
		}
	}
}

func TestDrainMarksAGiftCardSentWithTheQueueRow(t *testing.T) {
	card := map[string]any{"id": 9, "initial": 5000, "currency": "GBP", "to": "ann@example.com", "expires_at": nil, "order_id": 7}
	h, _ := giftMailHost(t, card)
	h.queue = []queuedMail{{ID: 5, Kind: mailGiftCardSent, OrderID: 7, Dedupe: "gift_card_sent:7:9"}}
	if err := drainMail(never, 10); err != nil {
		t.Fatal(err)
	}
	var done []call
	for _, c := range h.calls {
		if c.sql == sqlGiftSentDone {
			done = append(done, c)
		}
	}
	if len(h.mails) != 1 || len(done) != 1 || len(h.done) != 0 || done[0].args[0] != int64(5) || done[0].args[2] != int64(9) {
		t.Errorf("%d mails, done %v, plain done %v", len(h.mails), done, h.done)
	}
	for _, c := range h.calls {
		for _, a := range c.args {
			if s, ok := a.(string); ok && groupedCode.MatchString(s) {
				t.Errorf("a statement carries a code: %q", s)
			}
		}
	}
}
