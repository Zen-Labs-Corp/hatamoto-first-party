package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func withSite(h *fakeHost) {
	h.entities = append(h.entities, map[string]any{"id": "e1", "path": "/signin", "name": "Sign in", "url": "https://site.example.com/signin"})
}

func TestSendLink(t *testing.T) {
	h := newFakeHost(t)
	withSite(h)
	s := settings{SenderName: "The Team\nBcc: x", ReplyTo: "hello@example.com", PostalAddress: "1 Main Street, Town"}
	tok := newToken()
	if err := sendLink("ada@example.com", "signin", tok, s); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 1 {
		t.Fatalf("%d mails", len(h.mails))
	}
	m := h.mails[0]
	for k := range m {
		if k != "to" && k != "subject" && k != "text" && k != "html" {
			t.Errorf("mail.send argument %q", k)
		}
	}
	text := m["text"].(string)
	for _, want := range []string{"https://site.example.com/p/members/verify?t=" + tok, "1 Main Street, Town", "15 minutes", "Reply to: hello@example.com", "The Team Bcc: x"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if m["subject"] != "Your sign-in link" {
		t.Errorf("subject %v", m["subject"])
	}
	if to := m["to"].([]any); len(to) != 1 || to[0] != "ada@example.com" {
		t.Errorf("to %v", to)
	}
	if err := sendLink("ada@example.com", "confirm", tok, settings{}); err != nil || h.mails[1]["subject"] != "Confirm your email" {
		t.Fatalf("confirm mail: %v %v", err, h.mails[1]["subject"])
	}
}

func TestSendLinkFailures(t *testing.T) {
	h := newFakeHost(t)
	tok := newToken()
	// No entry at /signin: no origin, no mail.
	if err := sendLink("ada@example.com", "signin", tok, settings{}); err != errNoBase || len(h.mails) != 0 {
		t.Fatalf("no base: %v, %d mails", err, len(h.mails))
	}
	h.entities = append(h.entities, map[string]any{"id": "e1", "path": "/signin", "url": "javascript:alert(1)"})
	if err := sendLink("ada@example.com", "signin", tok, settings{}); err != errNoBase {
		t.Fatalf("bad scheme: %v", err)
	}
	h.entities[0]["url"] = "http://site.example.com/signin"
	h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "smtp to ada@example.com failed"}
	if err := sendLink("ada@example.com", "signin", tok, settings{}); err == nil {
		t.Fatal("mail failure not reported")
	}
	assertNoSecrets(t, h.logs, tok)
	if got := h.logs[len(h.logs)-1]; got != "signin: mail unavailable" {
		t.Errorf("log %q", got)
	}
}

func TestRateLimit(t *testing.T) {
	h := newFakeHost(t)
	useClock(t, t0)
	for i := 1; i <= 5; i++ {
		if !rateAllow("ada@example.com") {
			t.Fatalf("call %d refused", i)
		}
	}
	if rateAllow("ada@example.com") {
		t.Fatal("6th call allowed")
	}
	if !rateAllow("bob@example.com") {
		t.Fatal("another address shares the counter")
	}
	for k, ttl := range h.kvTTL {
		if ttl != 3600 || strings.Contains(k, "ada") || strings.Contains(k, "@") {
			t.Errorf("key %q ttl %d", k, ttl)
		}
	}
	// A new hour starts a new counter.
	useClock(t, t0.Add(time.Hour))
	if !rateAllow("ada@example.com") {
		t.Fatal("next hour refused")
	}
	// kv down: fail open.
	h.hostErr[sdk.FnKVGet] = &sdk.HostError{Code: sdk.ErrUnavailable}
	for i := 0; i < 10; i++ {
		if !rateAllow("ada@example.com") {
			t.Fatal("kv error refused")
		}
	}
}
