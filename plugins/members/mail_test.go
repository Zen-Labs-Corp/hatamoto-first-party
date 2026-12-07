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
	page, _ := m["html"].(string)
	for _, want := range []string{`<a href="https://site.example.com/p/members/verify?t=` + tok + `">`, "1 Main Street, Town", "The Team Bcc: x"} {
		if !strings.Contains(page, want) {
			t.Errorf("html lacks %q:\n%s", want, page)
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
	m := h.useModel()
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
	// The table holds a keyed hash, never the address.
	for k := range m.counters {
		if strings.Contains(k[0], "ada") || strings.Contains(k[0], "bob") || strings.Contains(k[0], "@") || len(k[0]) > 64 {
			t.Errorf("key %q", k[0])
		}
	}
	// A new hour starts a new counter, under a different key.
	useClock(t, t0.Add(time.Hour))
	if !rateAllow("ada@example.com") {
		t.Fatal("next hour refused")
	}
	if len(m.counters) != 3 {
		t.Fatalf("counters %v", m.counters)
	}
}

// Increments are atomic in the table, so a run of calls (the 4 instances of the
// plugin interleave like this) never counts fewer than were made.
func TestRateLimitCountsEveryCall(t *testing.T) {
	h := newFakeHost(t)
	m := h.useModel()
	useClock(t, t0)
	allowed := 0
	for i := 0; i < 20; i++ {
		if rateAllow("ada@example.com") {
			allowed++
		}
	}
	if allowed != signInsPerHour {
		t.Fatalf("%d allowed, want %d", allowed, signInsPerHour)
	}
	for _, n := range m.counters {
		if n != 20 {
			t.Fatalf("counter %d, want 20", n)
		}
	}
}

// A failing counter refuses (no fail open) and never calls kv.
func TestRateLimitFailsClosed(t *testing.T) {
	h := newFakeHost(t)
	h.useModel()
	useClock(t, t0)
	h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "ada@example.com"}
	for i := 0; i < 10; i++ {
		if rateAllow("ada@example.com") {
			t.Fatal("counter error allowed")
		}
	}
	if newMailAllow() {
		t.Fatal("counter error allowed a stranger")
	}
	assertNoSecrets(t, h.logs)
	if len(h.callsOf("kv.get"))+len(h.callsOf("kv.set")) != 0 {
		t.Fatal("kv used")
	}
}
