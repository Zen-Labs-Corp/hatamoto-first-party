package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var courseMailSettings = settings{SenderName: "The School", ReplyTo: "hello@example.com", PostalAddress: "1 Main Street, Town"}

func paidOrder() orderView {
	paid := time.Date(2026, 3, 2, 23, 30, 0, 0, time.UTC)
	total, tax := int64(8900), int64(1424)
	return orderView{ID: 42, Amount: 8900, Currency: "EUR", PaidAt: &paid, AmountTotal: &total, Tax: &tax}
}

func TestCourseMailBuilders(t *testing.T) {
	h := newFakeHost(t)
	withSite(h)
	until := time.Date(2026, 3, 16, 23, 30, 0, 0, time.UTC)

	w := welcomeFreeMail("Basics\nX", "https://site.example.com/p/members/verify?t=a")
	if w.Kind != "course_welcome_free" || w.Subject != "You're enrolled in Basics X" || w.LinkLead != "Open the course:" || w.Lines[0] != "You're enrolled in Basics X." {
		t.Errorf("welcome %+v", w)
	}

	r := receiptMail(paidOrder(), "Basics", false, until, "")
	want := []string{"Paid: EUR 89.00", "Tax: EUR 14.24", "Order 42, 2 March 2026", "You can withdraw until 16 March 2026 from your account: https://site.example.com/account"}
	if r.Subject != "Receipt: Basics" || strings.Join(r.Lines, "|") != strings.Join(want, "|") || r.Link != "" {
		t.Errorf("receipt %+v", r)
	}

	o := paidOrder()
	o.Tax = nil
	waiverAt := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	o.WaiverAt = &waiverAt
	r = receiptMail(o, "Basics", true, time.Time{}, "https://site.example.com/p/members/verify?t=b")
	want = []string{"Paid: EUR 89.00", "Order 42, 2 March 2026", "You asked to start at once on 2 March 2026 and agreed that you lose the 14-day right to withdraw."}
	if strings.Join(r.Lines, "|") != strings.Join(want, "|") || r.LinkLead != "Open this link to add Basics to your account:" || r.Link == "" {
		t.Errorf("waiver receipt %+v", r)
	}

	c := certificateMail("Basics\nX", "https://site.example.com/p/members/certificate?c=7KQ2-9MXD")
	if c.Kind != "course_certificate" || c.Subject != "Your certificate: Basics X" || c.Lines[0] != "You finished Basics X." || c.LinkLead != "Your certificate:" || !strings.HasSuffix(c.Link, "c=7KQ2-9MXD") {
		t.Errorf("certificate %+v", c)
	}

	a := withdrawalAckMail("Basics", 8900, "EUR")
	if a.Kind != "course_withdrawal_ack" || a.Subject != "Your withdrawal: Basics" || a.Lines[1] != "Refund: EUR 89.00" {
		t.Errorf("ack %+v", a)
	}
	full := refundMail("Basics", 8900, "EUR", true)
	part := refundMail("Basics", 1000, "EUR", false)
	if full.Kind != "course_refund" || full.Subject != "Refund: Basics" || full.Lines[0] != "We refunded EUR 89.00 for Basics." || full.Lines[len(full.Lines)-1] != "Your access has ended." {
		t.Errorf("full refund %+v", full)
	}
	if strings.Contains(strings.Join(part.Lines, " "), "access has ended") {
		t.Errorf("partial refund ends access: %+v", part)
	}
}

func TestSendCourseMail(t *testing.T) {
	h := newFakeHost(t)
	m := welcomeFreeMail("A <b>bold</b> course", "https://site.example.com/p/members/verify?t=tok&x=1")
	if err := sendCourseMail("ana@example.com", m, courseMailSettings); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 1 {
		t.Fatalf("%d mails", len(h.mails))
	}
	sent := h.mails[0]
	for k := range sent {
		if k != "to" && k != "subject" && k != "text" && k != "html" {
			t.Errorf("mail.send argument %q", k)
		}
	}
	text, page := sent["text"].(string), sent["html"].(string)
	for _, want := range []string{"Open the course:", "verify?t=tok&x=1", "The School", "Reply to: hello@example.com", "1 Main Street, Town"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	for _, want := range []string{"A &lt;b&gt;bold&lt;/b&gt; course", `<a href="https://site.example.com/p/members/verify?t=tok&amp;x=1">`, "The School", "Reply to: hello@example.com", "1 Main Street, Town"} {
		if !strings.Contains(page, want) {
			t.Errorf("html lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "<b>") {
		t.Errorf("html not escaped:\n%s", page)
	}
	if sent["subject"] != "You're enrolled in A <b>bold</b> course" {
		t.Errorf("subject %v", sent["subject"])
	}
}

func TestSendCourseMailFailure(t *testing.T) {
	h := newFakeHost(t)
	h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "smtp to ana@example.com failed"}
	m := refundMail("Basics", 100, "EUR", false)
	if err := sendCourseMail("ana@example.com", m, settings{}); err == nil {
		t.Fatal("mail failure not reported")
	}
	assertNoSecrets(t, h.logs)
	if got := h.logs[len(h.logs)-1]; got != "courses: mail course_refund unavailable" || strings.Contains(got, "@") {
		t.Errorf("log %q", got)
	}
}
