package main

import (
	"errors"
	"strings"
	"testing"
)

func TestClientMailSubjectsHoldOnlyTheReference(t *testing.T) {
	const name, email = "Priya <b>Shah</b>", "priya@example.com"
	var subjects []string
	s, _, _ := followupMail("Q-1042", name, "2027-01-02", "2027-01-09", "Acme")
	subjects = append(subjects, s)
	s, _, _ = expiredMail("Q-1042", name, "2027-01-09", "Acme")
	subjects = append(subjects, s)
	for _, kind := range []string{"accepted", "declined", "asked", "paid"} {
		s, _, _ = ownerMail(ownerNote{Kind: kind, Ref: "Q-1042", Customer: name, Email: email, Name: "Priya", Reason: "Declined: The price", Text: "secret words"})
		subjects = append(subjects, s)
	}
	for _, s := range subjects {
		if !strings.Contains(s, "Q-1042") || strings.ContainsAny(s, "<>@") || strings.Contains(s, "Priya") || strings.Contains(s, "Acme") || strings.Contains(s, "secret") {
			t.Errorf("subject %q holds more than the reference", s)
		}
	}
	for kind, want := range map[string]string{"accepted": "Quote Q-1042 accepted", "declined": "Quote Q-1042 declined",
		"asked": "Question about quote Q-1042", "paid": "Deposit paid for quote Q-1042"} {
		if got, _, _ := ownerMail(ownerNote{Kind: kind, Ref: "Q-1042"}); got != want {
			t.Errorf("%s subject = %q, want %q", kind, got, want)
		}
	}
}

func TestFollowupAndExpiredMailsHaveNoLink(t *testing.T) {
	_, text, htmlBody := followupMail("Q-1042", "Priya Shah", "2027-01-02", "2027-01-09", "Acme")
	for _, body := range []string{text, htmlBody} {
		if strings.Contains(body, "/quote?t=") || strings.Contains(body, "http") {
			t.Errorf("follow-up holds a link: %q", body)
		}
	}
	if !strings.Contains(text, "2 January 2027") || !strings.Contains(text, "9 January 2027") || !strings.HasPrefix(text, "Hi Priya,") {
		t.Errorf("follow-up text = %q", text)
	}
	_, text, htmlBody = expiredMail("Q-1042", "", "2027-01-09", "")
	for _, body := range []string{text, htmlBody} {
		if strings.Contains(body, "/quote?t=") || strings.Contains(body, "http") {
			t.Errorf("expired mail holds a link: %q", body)
		}
	}
	if !strings.HasPrefix(text, "Hello,") || !strings.Contains(text, "9 January 2027") {
		t.Errorf("expired text = %q", text)
	}
}

func TestOwnerMailEscapesCustomerWords(t *testing.T) {
	_, text, htmlBody := ownerMail(ownerNote{Kind: "asked", Ref: "Q-1", Customer: "<i>Bo</i>", Text: "Is <b>Friday</b> ok?"})
	if strings.Contains(htmlBody, "<b>") || strings.Contains(htmlBody, "<i>") || !strings.Contains(htmlBody, "&lt;b&gt;Friday&lt;/b&gt;") {
		t.Errorf("HTML is not escaped: %q", htmlBody)
	}
	if !strings.Contains(text, "Is <b>Friday</b> ok?") {
		t.Errorf("text lost the question: %q", text)
	}
	_, text, _ = ownerMail(ownerNote{Kind: "accepted", Ref: "Q-1", Customer: "Bo", Version: 2, Name: "Bo Lee", Total: "GBP 8568.00", Deposit: "GBP 1713.60", EarlyStart: true})
	for _, want := range []string{"version 2", "Bo Lee", "GBP 8568.00", "GBP 1713.60", "cancellation period"} {
		if !strings.Contains(text, want) {
			t.Errorf("accepted text lacks %q: %q", want, text)
		}
	}
}

func TestNotifyOwner(t *testing.T) {
	h := newFakeHost(t)
	notifyOwner(settings{}, ownerNote{Kind: "paid", Ref: "Q-1"})
	if len(h.mails) != 0 {
		t.Fatalf("mail sent without notify_email: %v", h.mails)
	}
	notifyOwner(settings{NotifyEmail: "owner@example.com"}, ownerNote{Kind: "paid", Ref: "Q-1"})
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Deposit paid for quote Q-1" {
		t.Fatalf("mails = %v", h.mails)
	}
	h.mailErr = errors.New("boom owner@example.com")
	notifyOwner(settings{NotifyEmail: "owner@example.com"}, ownerNote{Kind: "asked", Ref: "Q-1", Text: "words"})
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "owner@example.com") || strings.Contains(h.logs[0], "words") || !strings.Contains(h.logs[0], "asked") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestReviewMail(t *testing.T) {
	link, out := "https://g.page/r/abc/review", "https://example.com/p/quotes/optout?t=tok"
	subj, text, html := reviewMail("Priya Shah", "Acme", link, out)
	if subj != "How did we do?" {
		t.Errorf("subject = %q", subj)
	}
	for _, want := range []string{"Hi Priya,", link, out, "Thanks for choosing Acme."} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q: %q", want, text)
		}
	}
	if strings.Contains(strings.ToLower(text), "stop") || strings.Contains(html, "<script") {
		t.Errorf("text = %q", text)
	}
	_, other, _ := reviewMail("Tom Reed", "Acme", link, out)
	if strings.Replace(other, "Hi Tom,", "Hi Priya,", 1) != text {
		t.Error("the review text differs between customers")
	}
	_, plain, _ := reviewMail("", "", link, out)
	if !strings.Contains(plain, "Thanks for choosing us.") || !strings.HasPrefix(plain, "Hello,") {
		t.Errorf("plain = %q", plain)
	}
}

func TestReviewMailHTMLLinks(t *testing.T) {
	link, out := "https://g.page/r/abc?a=1&b=2", "https://example.com/p/quotes/optout?t=tok"
	_, _, body := reviewMail("Priya", "Acme", link, out)
	for _, want := range []string{
		`<a href="https://g.page/r/abc?a=1&amp;b=2">`,
		`<a href="` + out + `">` + out + `</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("html lacks %q: %q", want, body)
		}
	}
}

func TestOwnerMailNamesVersions(t *testing.T) {
	_, text, _ := ownerMail(ownerNote{Kind: "paid", Ref: "Q-1", Version: 3, Customer: "Priya", Deposit: "GBP 2.40"})
	if !strings.Contains(text, "version 3 of quote Q-1") {
		t.Errorf("paid mail = %q", text)
	}
	subject, text, _ := ownerMail(ownerNote{Kind: "unmatched", Ref: "Q-1", Version: 1, Latest: 2, Text: "cs_1", Deposit: "GBP 2.40"})
	for _, want := range []string{"version 1", "version 2", "Refund"} {
		if !strings.Contains(text, want) {
			t.Errorf("stale mail lacks %q: %q", want, text)
		}
	}
	if subject != "A Stripe payment needs your attention" {
		t.Errorf("subject = %q", subject)
	}
	_, text, _ = ownerMail(ownerNote{Kind: "unmatched", Ref: "Q-1", Version: 2, Latest: 2, Text: "cs_1", Deposit: "GBP 2.40"})
	if !strings.Contains(text, "the amount or currency differs") || strings.Contains(text, "Refund this payment") {
		t.Errorf("same-version mail = %q", text)
	}
}
