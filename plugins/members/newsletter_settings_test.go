package main

import (
	"strings"
	"testing"
)

func TestNLSettingsBlockReason(t *testing.T) {
	h := newFakeHost(t)
	h.entities = []map[string]any{{"path": "/signin", "url": "https://example.org/signin"}}
	site := nlSettings{settings: settings{PostalAddress: "1 Main St"}}
	with := func(f func(*nlSettings)) nlSettings { s := site; f(&s); return s }
	for _, tc := range []struct {
		name string
		s    nlSettings
		url  string
		want string
	}{
		{"site ok, origin from the post", site, "https://example.org/p/a", ""},
		{"site ok, origin from the sign-in page", site, "/p/a", ""},
		{"no postal address", nlSettings{}, "https://example.org/p/a", "postal address"},
		{"blank postal address", nlSettings{settings: settings{PostalAddress: " \n"}}, "https://example.org/p/a", "postal address"},
		{"postmark without token", with(func(s *nlSettings) {
			s.Provider, s.PostmarkStream, s.SenderEmail = "postmark", "broadcast", "a@example.org"
		}), "https://example.org/p/a", "Postmark server token"},
		{"postmark without sender", with(func(s *nlSettings) {
			s.Provider, s.PostmarkToken, s.PostmarkStream = "postmark", "tok", "broadcast"
		}), "https://example.org/p/a", "sender email"},
		{"postmark ok", with(func(s *nlSettings) {
			s.Provider, s.PostmarkToken, s.PostmarkStream, s.SenderEmail = "postmark", "tok", "broadcast", "a@example.org"
		}), "https://example.org/p/a", ""},
		{"ses without secret", with(func(s *nlSettings) {
			s.Provider, s.SESKey, s.SESRegion, s.SenderEmail = "ses", "k", "us-east-1", "a@example.org"
		}), "https://example.org/p/a", "Amazon SES secret key"},
		{"mailgun without domain", with(func(s *nlSettings) {
			s.Provider, s.MGKey, s.MGRegion, s.SenderEmail = "mailgun", "k", "eu", "a@example.org"
		}), "https://example.org/p/a", "Mailgun sending domain"},
		{"unknown provider", with(func(s *nlSettings) { s.Provider = "x" }), "https://example.org/p/a", "provider"},
	} {
		got := tc.s.blockReason(tc.url)
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want it to contain %q", tc.name, got, tc.want)
		}
	}
	// A secret value never appears in the reason.
	s := with(func(s *nlSettings) { s.Provider, s.PostmarkToken, s.SenderEmail = "postmark", "SECRET-TOKEN", "" })
	if got := s.blockReason("https://example.org/p/a"); strings.Contains(got, "SECRET-TOKEN") {
		t.Errorf("reason leaks a secret: %q", got)
	}
}

func TestNLSettingsBlockWithoutOrigin(t *testing.T) {
	newFakeHost(t) // no /signin entry: the site address is unknown
	s := nlSettings{settings: settings{PostalAddress: "1 Main St"}}
	if got := s.blockReason("/p/a"); !strings.Contains(got, "site address") {
		t.Fatalf("got %q", got)
	}
}

func TestNLSettingsLoadAndDefaults(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"postal_address":"1 Main St","email_provider":"mailgun","mailgun_webhook_signing_key":"k","track_opens":false}`
	s, err := loadNL()
	if err != nil {
		t.Fatal(err)
	}
	if s.PostalAddress != "1 Main St" || s.provider() != "mailgun" || s.MGHook != "k" || s.trackOpens() || !s.welcomeOn() {
		t.Fatalf("loaded %+v", s)
	}
	if (nlSettings{}).provider() != "site" {
		t.Fatal("default provider is not site")
	}
}
