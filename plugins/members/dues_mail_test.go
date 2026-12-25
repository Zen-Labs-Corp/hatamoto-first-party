package main

import (
	"strings"
	"testing"
)

func TestDuesMails(t *testing.T) {
	h := newFakeHost(t)
	withSite(h)
	s := settings{SenderName: "The Club", ReplyTo: "hello@example.com", PostalAddress: "1 Main Street, Town"}

	link := "https://invoice.stripe.com/i/acct_1/test_abc"
	if err := sendInvoiceSent("ada@example.com", "Full\nX", "GBP 480.00", "6 December 2027", link, s); err != nil {
		t.Fatal(err)
	}
	m := h.mails[0]
	text := m["text"].(string)
	if m["subject"] != "Your membership invoice" {
		t.Errorf("subject %v", m["subject"])
	}
	for _, want := range []string{"Full X membership", "Amount: GBP 480.00", "by 6 December 2027", link, "The Club", "Reply to: hello@example.com", "1 Main Street, Town"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(m["html"].(string), `<a href="`+link+`">`) {
		t.Errorf("html lacks link: %v", m["html"])
	}

	// A link that is not Stripe's invoice page is left out.
	for _, bad := range []string{"https://evil.example.com/i/x", "http://invoice.stripe.com/i/x", ""} {
		if err := sendInvoiceSent("ada@example.com", "Full", "GBP 480.00", "6 December 2027", bad, s); err != nil {
			t.Fatal(err)
		}
		if got := h.mails[len(h.mails)-1]["text"].(string); strings.Contains(got, "http") {
			t.Errorf("link %q reached the mail:\n%s", bad, got)
		}
	}

	if err := sendRenewalReminder("ada@example.com", "Full", "6 December 2027", true, 30, s); err != nil {
		t.Fatal(err)
	}
	r := h.mails[len(h.mails)-1]
	rt := r["text"].(string)
	if r["subject"] != "Your membership renews on 6 December 2027" || !strings.Contains(rt, "invoice") || !strings.Contains(rt, "https://site.example.com/account") {
		t.Errorf("reminder %v\n%s", r["subject"], rt)
	}
	if err := sendRenewalReminder("ada@example.com", "Full", "6 December 2027", false, 30, s); err != nil {
		t.Fatal(err)
	}
	if got := h.mails[len(h.mails)-1]["text"].(string); !strings.Contains(got, "card is charged") {
		t.Errorf("card reminder:\n%s", got)
	}
}
