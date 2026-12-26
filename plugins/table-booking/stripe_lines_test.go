package main

import (
	"errors"
	"testing"
	"time"
)

func linesSession(amount int64, kind string, lines []sessionLine) sessionIn {
	return sessionIn{Mode: "payment", Kind: kind, Booking: 7, Amount: amount, Currency: "EUR", Label: "Guided tour", Lines: lines, ExpiresAt: now().Add(time.Hour)}
}

func TestSessionLinesForm(t *testing.T) {
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_9","url":"https://checkout.stripe.com/c/pay/cs_test_9"}`}
	lines := []sessionLine{{"Guided tour, Adult", 2500, 2}, {"Guided tour, Child", 1000, 1}}
	if _, _, err := stripeCreateSession(testKeys(), linesSession(6000, "prepaid", lines), deadline{}); err != nil {
		t.Fatal(err)
	}
	got := formOf(t, h.calls[0])
	want := map[string]string{
		"line_items[0][quantity]":                       "2",
		"line_items[0][price_data][unit_amount]":        "2500",
		"line_items[0][price_data][currency]":           "eur",
		"line_items[0][price_data][product_data][name]": "Guided tour, Adult",
		"line_items[1][quantity]":                       "1",
		"line_items[1][price_data][unit_amount]":        "1000",
		"line_items[1][price_data][currency]":           "eur",
		"line_items[1][price_data][product_data][name]": "Guided tour, Child",
	}
	for k, v := range want {
		if got.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, got.Get(k), v)
		}
	}
	if _, ok := got["line_items[2][quantity]"]; ok {
		t.Error("a third line was sent")
	}
}

func TestSessionLinesRefused(t *testing.T) {
	ok := []sessionLine{{"Guided tour, Adult", 2500, 2}}
	cases := []struct {
		name string
		in   sessionIn
	}{
		{"sum differs", linesSession(5001, "prepaid", ok)},
		{"deposit kind", linesSession(5000, "deposit", ok)},
		{"zero qty", linesSession(0, "prepaid", []sessionLine{{"Guided tour", 2500, 0}})},
		{"zero unit", linesSession(0, "prepaid", []sessionLine{{"Guided tour", 0, 2}})},
		{"empty name", linesSession(5000, "prepaid", []sessionLine{{"", 2500, 2}})},
	}
	for _, c := range cases {
		h := newProviderHost(t)
		if _, _, err := stripeCreateSession(testKeys(), c.in, deadline{}); !errors.Is(err, errProviderRefused) {
			t.Errorf("%s: err %v, want refused", c.name, err)
		}
		if len(h.calls) != 0 {
			t.Errorf("%s: the provider was called", c.name)
		}
	}
}

func TestSessionWithoutLinesKeepsOneLine(t *testing.T) {
	h := newProviderHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"200", `{"id":"cs_test_8","url":"https://checkout.stripe.com/c/pay/cs_test_8"}`}
	if _, _, err := stripeCreateSession(testKeys(), linesSession(5000, "prepaid", nil), deadline{}); err != nil {
		t.Fatal(err)
	}
	got := formOf(t, h.calls[0])
	if got.Get("line_items[0][quantity]") != "1" || got.Get("line_items[0][price_data][unit_amount]") != "5000" {
		t.Errorf("form %v", got)
	}
}
