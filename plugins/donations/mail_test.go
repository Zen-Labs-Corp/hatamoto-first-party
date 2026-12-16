package main

import (
	"strings"
	"testing"
	"time"
)

func testGift() giftView {
	return giftView{ID: 7, FirstName: "Grace", LastName: "Hopper", Email: "donor@example.org", Tribute: "Ada",
		Label: "Roof fund", Currency: "GBP", AmountMinor: 2500, PaidAt: time.Date(2027, 1, 2, 15, 4, 0, 0, time.UTC)}
}

func mailSettings() settings {
	s := defaultSettings()
	s.ReceiptSender, s.RegisteredNumber, s.StatementText = "Example Trust", "R-123", "No goods were provided."
	s.NotifyMode, s.NotifyEmail = "each", "owner@example.org"
	return s
}

func TestReceiptMail(t *testing.T) {
	m := receiptMail(mailSettings(), testGift())
	if m.To != "donor@example.org" || m.Subject != "Receipt for your gift of £25" {
		t.Fatalf("to/subject %q %q", m.To, m.Subject)
	}
	for _, w := range []string{"Dear Grace,", "Received by: Example Trust", "Registered number: R-123", "Amount: £25",
		"Date: 2 January 2027", "For: Roof fund", "In memory of: Ada", "Gift reference: G-7", "No goods were provided."} {
		if !strings.Contains(m.Text, w) {
			t.Errorf("receipt lacks %q:\n%s", w, m.Text)
		}
	}
}

func TestReceiptMailOptionalLines(t *testing.T) {
	g := testGift()
	g.FirstName, g.Tribute = "", ""
	s := mailSettings()
	s.ReceiptSender, s.RegisteredNumber = "", ""
	m := receiptMail(s, g)
	for _, w := range []string{"Received by", "Registered number", "In memory of"} {
		if strings.Contains(m.Text, w) {
			t.Errorf("receipt holds %q", w)
		}
	}
	if !strings.HasPrefix(m.Text, "Dear friend,") {
		t.Errorf("text %q", m.Text)
	}
}

func TestReceiptMailStripsControls(t *testing.T) {
	g := testGift()
	g.Tribute = "Ada\x00\x07\r\nBcc: x@example.org"
	m := receiptMail(mailSettings(), g)
	if strings.ContainsAny(m.Text[strings.Index(m.Text, "In memory"):strings.Index(m.Text, "Gift reference")-1], "\x00\x07\r") ||
		strings.Contains(m.Text, "Ada\nBcc") {
		t.Errorf("control characters kept:\n%q", m.Text)
	}
}

func TestNoticeMail(t *testing.T) {
	m := noticeMail(mailSettings(), testGift())
	if m.To != "owner@example.org" || m.Subject != "New gift: £25 for Roof fund" {
		t.Fatalf("%q %q", m.To, m.Subject)
	}
	if strings.Contains(m.Text, "@") || !strings.Contains(m.Text, "Grace Hopper") || !strings.Contains(m.Text, "2 January 2027") {
		t.Errorf("text %q", m.Text)
	}
	g := testGift()
	g.FirstName, g.LastName = "", ""
	if m := noticeMail(mailSettings(), g); !strings.Contains(m.Text, "Anonymous") {
		t.Errorf("text %q", m.Text)
	}
}

func TestDigestMail(t *testing.T) {
	s := mailSettings()
	day := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	g1, g2, g3 := testGift(), testGift(), testGift()
	g2.AmountMinor, g2.FirstName, g2.LastName = 3000, "", ""
	g3.AmountMinor = 3000
	m := digestMail(s, day, []giftView{g1, g2, g3}, 8500)
	if m.Subject != "Gifts on 2 January 2027: 3, total £85" {
		t.Errorf("subject %q", m.Subject)
	}
	if n := strings.Count(m.Text, "\n"); n != 3 || !strings.Contains(m.Text, "15:04  £30  Roof fund  Anonymous") {
		t.Errorf("%d lines:\n%s", n, m.Text)
	}
	if digestMail(s, day, nil, 0) != (outMail{}) {
		t.Error("an empty digest is not the zero value")
	}
}

func TestMailSendsToOneAddress(t *testing.T) {
	h := newFakeHost(t)
	s := mailSettings()
	if err := sendReceipt(s, testGift()); err != nil {
		t.Fatal(err)
	}
	if err := sendNotice(s, testGift()); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 2 {
		t.Fatalf("%d mails", len(h.mails))
	}
	for _, m := range h.mails {
		if to, _ := m["to"].([]string); len(to) != 1 {
			t.Errorf("to = %v", m["to"])
		}
	}
	s.NotifyMode = "daily"
	_ = sendNotice(s, testGift())
	s.NotifyMode, s.NotifyEmail = "each", ""
	_ = sendNotice(s, testGift())
	if len(h.mails) != 2 {
		t.Errorf("notice sent when off: %d mails", len(h.mails))
	}
}

func TestReceiptMailRecurring(t *testing.T) {
	g := testGift()
	g.AmountMinor, g.Frequency, g.ManageURL = 1000, "monthly", "https://example.org/donate/manage"
	m := receiptMail(mailSettings(), g)
	if m.Subject != "Receipt for your monthly gift of £10" {
		t.Errorf("subject %q", m.Subject)
	}
	for _, w := range []string{"Thank you for giving £10 a month to Roof fund.", "Frequency: monthly", "Gift reference: G-7",
		"Manage your monthly gift: https://example.org/donate/manage\n"} {
		if !strings.Contains(m.Text, w) {
			t.Errorf("receipt lacks %q:\n%s", w, m.Text)
		}
	}
	if strings.Contains(m.Text, "?t=") {
		t.Error("a receipt holds a manage token")
	}
}

func TestSendReceiptRecurringAddsManageLink(t *testing.T) {
	h := newFakeHost(t)
	g := testGift()
	g.Frequency = "yearly"
	if err := sendReceipt(mailSettings(), g); err != nil {
		t.Fatal(err)
	}
	text, _ := h.mails[0]["text"].(string)
	if !strings.Contains(text, "a year") || !strings.Contains(text, "/donate/manage") {
		t.Errorf("text:\n%s", text)
	}
}
