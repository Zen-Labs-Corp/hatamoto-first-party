package main

import (
	"strings"
	"testing"
)

func TestSendSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlSend)
	assertGuardWords(t, sqlSentList)
	assertGuardWords(t, sqlMailLog)
	if strings.Contains(strings.ToLower(sqlSend), "unique") {
		t.Error("send once must come from the statement, not a constraint")
	}
}

// sendPost posts a send form for the fixture gallery.
func sendPost(t *testing.T, body, cookie string) (status int, loc string) {
	t.Helper()
	res := publicPost(t, "/send/{code}", map[string]string{"code": doorCode}, body, map[string]string{"s": cookie}, "")
	return res.Status, res.Headers["Location"]
}

const sendLoc = "/g/abc1234567?view=send"

// TestSendRouteRules checks the redirect, the message cap and that refusals write nothing.
func TestSendRouteRules(t *testing.T) {
	tok := strings.Repeat("1", 64)
	h := pickerFake(t, map[string]any{"visitor": 12}, 0)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlSend:
			return "null", nil
		}
		return inner(c)
	}
	sent := func() []call {
		var out []call
		for _, c := range h.calls {
			if c.sql == sqlSend {
				out = append(out, c)
			}
		}
		return out
	}
	if s, loc := sendPost(t, "message=Thank+you", tok); s != 303 || loc != sendLoc {
		t.Errorf("send: %d %q", s, loc)
	}
	if c := sent(); len(c) != 1 || c[0].args[2] != "Thank you" || c[0].args[1] != float64(12) {
		t.Errorf("send calls = %+v", c)
	}
	h.calls = nil
	if s, loc := sendPost(t, "message="+strings.Repeat("a", 2001), tok); s != 303 || loc != sendLoc || len(h.calls) != 0 {
		t.Errorf("2001 characters: %d %q, %d host calls", s, loc, len(h.calls))
	}
	sendPost(t, "message="+strings.Repeat("a", 2000), tok)
	if len(sent()) != 1 {
		t.Error("a 2000-character message was not sent")
	}
	if s, _ := sendPost(t, "message="+strings.Repeat("a", 25000), tok); s != 413 {
		t.Errorf("oversize: %d", s)
	}
	if s, loc := sendPost(t, "", tok); s != 303 || loc != sendLoc || len(sent()) != 2 {
		t.Errorf("empty message: %d %q", s, loc)
	}
}

// TestSendRouteRefusals checks a door, preview or closed refusal does not reach sqlSend.
func TestSendRouteRefusals(t *testing.T) {
	tok := strings.Repeat("2", 64)
	for _, g := range []map[string]any{{"session": false}, {"preview": true}, {"closed": true}} {
		h := pickerFake(t, g, 0)
		if s, loc := sendPost(t, "message=x", tok); s != 303 || loc != sendLoc {
			t.Errorf("%v: %d %q", g, s, loc)
		}
		for _, c := range h.calls {
			if c.sql == sqlSend {
				t.Errorf("%v: sent", g)
			}
		}
	}
}
