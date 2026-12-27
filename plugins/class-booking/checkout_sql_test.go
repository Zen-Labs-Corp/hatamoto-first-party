package main

import (
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestStartCheckoutRetries(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"reason":"retry"}`, nil }
	res, err := startCheckout(1, 2, 3, "", defaultSettings())
	if err != nil || res.Reason != "busy" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(h.calls) != bookTries {
		t.Errorf("%d tries, want %d", len(h.calls), bookTries)
	}
	n := 0
	h.answer = func(call) (string, error) {
		n++
		if n < 3 {
			return `{"reason":"retry"}`, nil
		}
		return `{"reason":"ok","purchase_id":7,"booking_id":8,"kind":"pack","price_id":"price_1","email":"a@example.test"}`, nil
	}
	res, err = startCheckout(1, 2, 3, "", defaultSettings())
	if err != nil || res.Reason != "ok" || res.PurchaseID != 7 || res.BookingID != 8 || res.PriceID != "price_1" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestStartCheckoutActiveKeyAlready(t *testing.T) {
	h := newFakeHost(t)
	held := `true`
	checks := 0
	// the message names no constraint: the state decides, not the text
	h.answer = func(c call) (string, error) {
		if c.sql == activeBookingSQL {
			checks++
			return held, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: anything"}
	}
	res, err := startCheckout(1, 2, 3, "", defaultSettings())
	if err != nil || res.Reason != "already" {
		t.Fatalf("%+v %v", res, err)
	}
	held = `false`
	if _, err := startCheckout(1, 2, 3, "", defaultSettings()); err == nil {
		t.Error("a refusal without an active booking must be returned")
	}
	checks = 0
	h.answer = func(c call) (string, error) {
		if c.sql == activeBookingSQL {
			checks++
		}
		return "", &sdk.HostError{Code: sdk.ErrUnavailable}
	}
	if _, err := startCheckout(1, 2, 3, "", defaultSettings()); err == nil {
		t.Error("a host failure must be returned")
	}
	if checks != 0 {
		t.Errorf("%d follow-up queries after a host failure", checks)
	}
}

func TestStartCheckoutSQLParams(t *testing.T) {
	assertGuardWords(t, startCheckoutSQL)
	assertGuardWords(t, releasePurchaseSQL)
	assertGuardWords(t, storeCheckoutSQL)
	for n := 1; n <= 6; n++ {
		if !strings.Contains(startCheckoutSQL, "$"+string(rune('0'+n))+"::") {
			t.Errorf("$%d is not used with a cast", n)
		}
	}
	if regexp.MustCompile(`\$[8-9]`).MatchString(startCheckoutSQL) {
		t.Error("an argument past $7")
	}
	if !strings.Contains(startCheckoutSQL, "claim_seq = x.claim_seq + 1") || !strings.Contains(startCheckoutSQL, "x.claim_seq = s.claim_seq") {
		t.Error("the hold does not use the claim_seq guard")
	}
	if strings.Contains(startCheckoutSQL, "cb_credits") {
		t.Error("a hold writes no credit")
	}
}

func TestStartCheckoutSendsTheHoldRule(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"reason":"ok"}`, nil }
	s := defaultSettings()
	s.HoldMinutes, s.TermsVersion = 45, 3
	if _, err := startCheckout(11, 12, 13, "", s); err != nil {
		t.Fatal(err)
	}
	a := h.calls[0].args
	if len(a) != 7 || a[0] != int64(11) || a[1] != int64(12) || a[2] != int64(13) || a[3] != 45 || a[4] != 3 {
		t.Errorf("args %v", a)
	}
}
