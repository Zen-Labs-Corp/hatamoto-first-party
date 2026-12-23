package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestQuoteMail(t *testing.T) {
	tok := newToken()
	until := time.Date(2027, 1, 7, 0, 0, 0, 0, time.UTC)
	subj, text, html := quoteMail("Q-1042", "Ada Lovelace", "https://example.com", tok, until, "Acme <Ltd>")
	if subj != "Your quote Q-1042 from Acme <Ltd>" {
		t.Errorf("subject = %q", subj)
	}
	if strings.Contains(subj, tok) || strings.Contains(subj, "Ada") {
		t.Error("subject holds the token or a name")
	}
	if !strings.Contains(text, "Hi Ada,") || !strings.Contains(text, "https://example.com/quote?t="+tok) || !strings.Contains(text, "Valid until 7 January 2027.") {
		t.Errorf("text = %q", text)
	}
	if !strings.Contains(html, `href="https://example.com/quote?t=`+tok+`"`) {
		t.Errorf("html = %q", html)
	}
	subj, text, _ = quoteMail("Q-1", "", "https://example.com", tok, until, "")
	if subj != "Your quote Q-1" || !strings.HasPrefix(text, "Hello,") {
		t.Errorf("bare = %q %q", subj, text)
	}
	_, _, html = quoteMail("Q-1", `<b>x</b>`, "https://example.com", tok, until, "")
	if strings.Contains(html, "<b>") {
		t.Errorf("name not escaped: %q", html)
	}
	subj, _, _ = quoteMail("Q-1", "A", "https://example.com", tok, until, "Evil\r\nBcc: x")
	if strings.ContainsAny(subj, "\r\n") {
		t.Errorf("subject has a line break: %q", subj)
	}
}

func TestSiteOrigin(t *testing.T) {
	h := newFakeHost(t)
	if siteOrigin() != "" {
		t.Error("origin without entity must be empty")
	}
	h.entity = func(a map[string]any) (string, error) {
		if a["path"] != "/quote" {
			t.Errorf("path = %v", a["path"])
		}
		return `{"url":"https://shop.example.com/quote?x=1"}`, nil
	}
	if got := siteOrigin(); got != "https://shop.example.com" {
		t.Errorf("origin = %q", got)
	}
	h.entity = func(map[string]any) (string, error) { return `{"url":"javascript:alert(1)"}`, nil }
	if siteOrigin() != "" {
		t.Error("non-http origin accepted")
	}
}

func TestSendQuoteMailAndErrors(t *testing.T) {
	h := newFakeHost(t)
	if err := sendQuoteMail("a@b.c", "s", "t", "<p>h</p>"); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 1 || h.mails[0]["subject"] != "s" {
		t.Fatalf("mails = %v", h.mails)
	}
	if _, ok := h.mails[0]["private"]; ok {
		t.Error("private flag set")
	}
	for code, want := range map[string]string{
		sdk.ErrRateLimited: "the hourly mail limit is reached",
		sdk.ErrUnavailable: "mail is not set up on this site",
		"other":            "the mail service failed",
	} {
		h.mailErr = &sdk.HostError{Code: code}
		err := sendQuoteMail("a@b.c", "s", "t", "h")
		if err == nil || mailErrorText(err) != want {
			t.Errorf("%s -> %v %q", code, err, mailErrorText(err))
		}
	}
}

func TestSendMailHeaders(t *testing.T) {
	h := newFakeHost(t)
	if err := sendMail("a@b.c", "s", "t", "h", "https://example.com/p/quotes/optout?t=x"); err != nil {
		t.Fatal(err)
	}
	hd, _ := h.mails[0]["headers"].(map[string]string)
	if hd[sdk.HeaderListUnsubscribe] != "<https://example.com/p/quotes/optout?t=x>" || hd[sdk.HeaderListUnsubscribePost] != sdk.ListUnsubscribeOneClick {
		t.Errorf("headers = %v", h.mails[0]["headers"])
	}
	for _, u := range []string{"", "http://example.com/p/quotes/optout?t=x"} {
		if err := sendMail("a@b.c", "s", "t", "h", u); err != nil {
			t.Fatal(err)
		}
	}
	if err := sendQuoteMail("a@b.c", "s", "t", "h"); err != nil {
		t.Fatal(err)
	}
	for _, m := range h.mails[1:] {
		if _, ok := m["headers"]; ok {
			t.Errorf("headers sent: %v", m)
		}
	}
}
