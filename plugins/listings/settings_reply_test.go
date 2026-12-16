package main

import (
	"strings"
	"testing"
)

func TestReplyDefaults(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	for _, k := range append([]string{"", "viewing", "offer"}, replyKinds...) {
		if got := s.replyText(k); got != defaultReply {
			t.Errorf("replyText(%q) = %q", k, got)
		}
	}
}

func TestReplySettingIsCleanedAndCapped(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"reply_finance":"Hello\u0007 there","reply_info":"` + strings.Repeat("x", 1200) + `","reply_test_drive":"   "}`
	s := loadSettings()
	if got := s.replyText("finance"); strings.ContainsRune(got, 7) || !strings.HasPrefix(got, "Hello") || !strings.HasSuffix(got, "there") {
		t.Errorf("finance = %q", got)
	}
	if got := len([]rune(s.replyText("info"))); got != maxReply {
		t.Errorf("info has %d runes, want %d", got, maxReply)
	}
	if got := s.replyText("test_drive"); got != defaultReply {
		t.Errorf("empty value gave %q", got)
	}
}

func TestReplyHostErrorKeepsDefaults(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `not json`
	if got := loadSettings().replyText("finance"); got != defaultReply {
		t.Errorf("got %q", got)
	}
}
