package main

import (
	"net/http"
	"testing"
)

func TestConfirmKindWord(t *testing.T) {
	for _, c := range []struct{ name, row, want string }{
		{"other kind", `{"submission_id":"s1","form_slug":"listing-finance","entity_id":"e1","kind":"finance"}`, "Your appointment is confirmed: Thu 14 Jan, 10:30"},
		{"viewing", `{"submission_id":"s1","form_slug":"listing-enquiry","entity_id":"e1","kind":"viewing"}`, "Your viewing is confirmed: Thu 14 Jan, 10:30"},
		{"no kind", confirmRow, "Your viewing is confirmed: Thu 14 Jan, 10:30"},
	} {
		h := confirmHost(t, "https://example.com/entries/orchard-row", map[string]any{"email": "ada@example.com"})
		row := c.row
		h.answer = func(call) (string, error) { return row, nil }
		code, body := confirmAt(t, owner, "5", confirmBody)
		if code != http.StatusOK || len(h.sent) != 1 || h.sent[0].Subject != c.want {
			t.Errorf("%s: %d %v sent=%d", c.name, code, body, len(h.sent))
		}
	}
}
