package main

import (
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestMailSubject checks every subject shape fits core's one-line limit whatever the title holds.
func TestMailSubject(t *testing.T) {
	long := strings.Repeat("é", 200)
	for _, c := range []struct{ prefix, suffix string }{
		{"Your gallery: ", ""},
		{"Reminder: ", " closes on 14 June 2027"},
		{"Your gallery has closed: ", ""},
	} {
		got := mailSubject(c.prefix, long, c.suffix)
		if len(got) > maxSubject || !utf8.ValidString(got) || !strings.HasPrefix(got, c.prefix) || !strings.HasSuffix(got, c.suffix) {
			t.Errorf("subject %q: %d bytes, valid %v", got, len(got), utf8.ValidString(got))
		}
		if got := mailSubject(c.prefix, "Smith\r\nBcc: x\twedding", c.suffix); strings.ContainsAny(got, "\r\n\t") {
			t.Errorf("control characters kept: %q", got)
		}
	}
	if got := mailSubject("Reminder: ", "Smith wedding", " closes on 14 June"); got != "Reminder: Smith wedding closes on 14 June" {
		t.Errorf("short title changed: %q", got)
	}
}

// TestInviteLongTitleSubject checks an invite for a 200-rune title still sends, with a subject core accepts.
func TestInviteLongTitleSubject(t *testing.T) {
	h := inviteFake(t, map[string]any{"title": strings.Repeat("é", 200)})
	if code, body := adminRequest(t, invitePost("3", `{}`, asOwner)); code != http.StatusOK {
		t.Fatalf("invite = %d %v", code, body)
	}
	m := h.mails()
	if s, _ := m[0]["subject"].(string); len(m) != 1 || s == "" || len(s) > maxSubject {
		t.Errorf("mails = %v", m)
	}
}
