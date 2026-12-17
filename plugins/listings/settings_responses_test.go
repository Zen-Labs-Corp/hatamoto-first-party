package main

import (
	"strings"
	"testing"
)

func TestResponseSettingsDefaults(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if s.ResponseDigest != "instant" || s.DeclineText != defaultDeclineText {
		t.Errorf("defaults = %q, %q", s.ResponseDigest, s.DeclineText)
	}
}

func TestResponseDigestDefaultValues(t *testing.T) {
	h := newFakeHost(t)
	for raw, want := range map[string]string{"daily": "daily", "instant": "instant", "weekly": "instant", "": "instant", "DAILY": "instant"} {
		h.settings = `{"response_digest_default":"` + raw + `"}`
		if got := loadSettings().ResponseDigest; got != want {
			t.Errorf("%q gave %q, want %q", raw, got, want)
		}
	}
}

func TestResponseDeclineTextIsCleanedAndCapped(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"response_decline_text":"Sorry\u0007 about that"}`
	if got := loadSettings().DeclineText; strings.ContainsRune(got, 7) || !strings.HasPrefix(got, "Sorry") || !strings.HasSuffix(got, "that") {
		t.Errorf("text = %q", got)
	}
	h.settings = `{"response_decline_text":"` + strings.Repeat("x", 1200) + `"}`
	if got := len([]rune(loadSettings().DeclineText)); got != maxReply {
		t.Errorf("has %d runes, want %d", got, maxReply)
	}
	h.settings = `{"response_decline_text":"   "}`
	if got := loadSettings().DeclineText; got != defaultDeclineText {
		t.Errorf("empty value gave %q", got)
	}
}
