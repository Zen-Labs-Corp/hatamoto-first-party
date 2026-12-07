package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func TestAdapterSite(t *testing.T) {
	for _, tc := range []struct {
		name  string
		quota int
		want  int
	}{{"quota 360", 360, 3}, {"no mail in permissions", 0, 3}, {"tiny quota", 10, 1}, {"quota 1200", 1200, 10}} {
		t.Run(tc.name, func(t *testing.T) {
			h := useNLHost(t)
			h.quota = tc.quota
			p, err := pickProvider(nlSettings{})
			if err != nil || p.name() != "site" {
				t.Fatalf("pick: %v", err)
			}
			msgs := testMsgs(12, 1)
			for i := range msgs {
				msgs[i].HTML = `<a href="https://example.com/p/members/unsubscribe?t=x">Unsubscribe</a> 1 Main Street`
			}
			if p.maxClaim() != tc.want {
				t.Fatalf("maxClaim %d, want %d", p.maxClaim(), tc.want)
			}
			var res []sendResult
			for _, b := range p.chunk(msgs) {
				res = append(res, p.send(b, nil)...)
			}
			if len(res) != tc.want || len(h.mails) != tc.want {
				t.Fatalf("%d results, %d mails, want %d", len(res), len(h.mails), tc.want)
			}
			for _, m := range h.mails {
				if to, _ := m["to"].([]any); len(to) != 1 {
					t.Errorf("to %v", m["to"])
				}
				if html, _ := m["html"].(string); !strings.Contains(html, "unsubscribe?t=") || !strings.Contains(html, "1 Main Street") {
					t.Errorf("html %q", html)
				}
			}
		})
	}
}

// A rate_limited or unavailable reply stops the tick: the rest stays queued.
func TestAdapterSiteStops(t *testing.T) {
	for _, code := range []string{sdk.ErrRateLimited, sdk.ErrUnavailable} {
		h := useNLHost(t)
		h.quota = 1200
		h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: code, Message: "x"}
		p := &siteMail{}
		var res []sendResult
		for _, b := range p.chunk(testMsgs(5, 1)) {
			res = append(res, p.send(b, nil)...)
		}
		if len(res) != 1 || res[0].Outcome != outRetry || len(h.callsOf(sdk.FnMailSend)) != 1 {
			t.Errorf("%s: %+v, %d calls", code, res, len(h.callsOf(sdk.FnMailSend)))
		}
	}
	h := useNLHost(t)
	h.quota = 1200
	h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "x"}
	p := &siteMail{}
	res := p.send(testMsgs(2, 1), nil)
	if len(res) != 2 || res[0].Outcome != outFailed {
		t.Errorf("invalid_argument: %+v", res)
	}
}

// mail.send refuses a subject over 200 bytes, so a long non-Latin one is cut
// on a rune boundary before the call.
func TestAdapterSiteLongSubject(t *testing.T) {
	h := useNLHost(t)
	h.quota = 1200
	p := &siteMail{}
	m := testMsgs(1, 1)
	m[0].Subject = strings.Repeat("日本語", 40)
	if res := p.send(m, nil); len(res) != 1 || res[0].Outcome != outSent {
		t.Fatalf("result %+v", res)
	}
	if got, _ := h.mails[0]["subject"].(string); len(got) > 200 || !utf8.ValidString(got) || got == "" {
		t.Errorf("subject %d bytes valid=%v", len(got), utf8.ValidString(got))
	}
}
