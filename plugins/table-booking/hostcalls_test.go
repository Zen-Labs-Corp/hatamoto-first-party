package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestSendMailOneLineSubject(t *testing.T) {
	h := newFakeHost(t)
	if err := sendMail("a@example.com", "Your table\r\n  for  two "+strings.Repeat("x", 300), "text", "<p>html</p>"); err != nil {
		t.Fatal(err)
	}
	m := h.mails[0]
	if len(m.To) != 1 || m.To[0] != "a@example.com" || strings.ContainsAny(m.Subject, "\r\n") || len([]rune(m.Subject)) != 200 ||
		!strings.HasPrefix(m.Subject, "Your table for two x") || m.Text != "text" || m.HTML != "<p>html</p>" {
		t.Errorf("mail = %+v", m)
	}
}

func TestSendMailReturnsHostError(t *testing.T) {
	h := newFakeHost(t)
	h.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrRateLimited} }
	var he *sdk.HostError
	if err := sendMail("a@example.com", "s", "t", ""); !errors.As(err, &he) || he.Code != sdk.ErrRateLimited {
		t.Errorf("err = %v", err)
	}
}

// TestSealSkipsEmpty: an empty plaintext makes no host call and returns "".
func TestSealSkipsEmpty(t *testing.T) {
	h := newFakeHost(t)
	got, err := seal("", "diet:1")
	if got != "" || err != nil {
		t.Errorf("seal(empty) = %q, %v", got, err)
	}
	if len(h.calls) != 0 {
		t.Errorf("host calls: %v", h.calls)
	}
}

func TestSealAndOpenContext(t *testing.T) {
	h := newFakeHost(t)
	sealed, err := seal("no nuts", "diet:7")
	if err != nil || sealed == "" {
		t.Fatalf("seal = %q, %v", sealed, err)
	}
	if got, ok := open(sealed, "diet:7"); !ok || got != "no nuts" {
		t.Errorf("open = %q, %v", got, ok)
	}
	if _, ok := open(sealed, "diet:8"); ok {
		t.Error("a value sealed for another booking opened")
	}
	if _, ok := open("", "diet:7"); ok {
		t.Error("an empty value opened")
	}
	if _, err := seal("x", ""); err == nil {
		t.Error("an empty context was accepted")
	}
	h.sealOff = true
	if _, err := seal("x", "diet:7"); err == nil {
		t.Error("seal worked with sealing off")
	}
	if _, ok := open(sealed, "diet:7"); ok {
		t.Error("open worked with sealing off")
	}
}

func TestSiteOrigin(t *testing.T) {
	h := newFakeHost(t)
	if got := siteOrigin(); got != "" {
		t.Errorf("unavailable host: origin = %q", got)
	}
	h.entities = func(string, map[string]any) (string, error) {
		return `{"url":"https://example.com/reserve?x=1"}`, nil
	}
	if got := siteOrigin(); got != "https://example.com" {
		t.Errorf("origin = %q", got)
	}
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"javascript:alert(1)"}`, nil }
	if got := siteOrigin(); got != "" {
		t.Errorf("origin of a non-http url = %q", got)
	}
}
