package main

import (
	"bytes"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// balanceHost answers the lookup statements: the window count and the card
// (card is the cardByCode JSON, or null) and records the code hashes asked.
func balanceHost(t *testing.T, card string) (*flowHost, *[]string) {
	t.Helper()
	h := newFlowHost(t, nil)
	var asked []string
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "INSERT INTO tb_meta (key, value, expires_at) VALUES ($1::text, '1'"):
			return `1`, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT jsonb_build_object('id', id, 'kind', kind, 'state', state, 'balance'"):
			asked = append(asked, c.args[0].(string))
			return card, nil
		case strings.HasPrefix(c.sql, "INSERT INTO tb_meta (key, value, expires_at) VALUES ($1::text, $2::text"):
			return `1`, nil
		}
		return inner(c)
	}
	return h, &asked
}

func balancePost(code string) string {
	res, _ := serve(formPost("/gift-cards/balance", "code", code, "ft", freshToken()))
	path, q := loc(res)
	if t := q.Get("t"); t != "" {
		return path + "?t"
	}
	return path + "?step=" + q.Get("step")
}

func cardJSON(state string) string {
	return `{"id":4,"kind":"money","state":"` + state + `","balance":5000,"amount":5000,"uses_left":0,"valid_until":"2099-01-01T00:00:00Z","experience":"","party":0,"currency":"EUR","tail":"2345"}`
}

func TestBalanceNeedsFullCode(t *testing.T) {
	h, asked := balanceHost(t, cardJSON("active"))
	key := bytes.Repeat([]byte{0xab}, 32)
	for _, in := range []string{"ABCD234", "", "GC-ABCD-234", "ABCD-2345-6", "ABCD234U", "💥💥💥💥💥💥💥💥"} {
		if got := balancePost(in); got != "/gift-cards/balance?step=notfound" {
			t.Errorf("%q -> %s", in, got)
		}
	}
	if len(*asked) != 0 {
		t.Fatalf("a short or bad code reached the lookup: %v", *asked)
	}
	// Prefix, case, dashes and spaces do not matter; the hash is of the body.
	want := codeHash(key, "ABCD2345")
	for _, in := range []string{"GC-ABCD-2345", "abcd2345", "abcd 2345", "XY-abcd-2345", "ABCD-2345"} {
		if got := balancePost(in); got != "/gift-cards/balance?t" {
			t.Errorf("%q -> %s", in, got)
		}
	}
	for _, got := range *asked {
		if got != want {
			t.Errorf("looked up %q, want %q", got, want)
		}
	}
	// The code never reaches a statement as text, a log line or a URL.
	for _, c := range h.calls {
		for _, a := range c.args {
			if s, _ := a.(string); strings.Contains(strings.ToUpper(s), "ABCD2345") {
				t.Errorf("code in a statement argument: %.30q", c.sql)
			}
		}
	}
	for _, l := range h.logs {
		if strings.Contains(strings.ToUpper(l), "ABCD") {
			t.Errorf("code in a log line %q", l)
		}
	}
}

func TestBalanceUniformNotFound(t *testing.T) {
	for _, card := range []string{"null", cardJSON("pending"), cardJSON("void")} {
		balanceHost(t, card)
		if got := balancePost("GC-ABCD-2345"); got != "/gift-cards/balance?step=notfound" {
			t.Errorf("card %.40s -> %s", card, got)
		}
	}
	balanceHost(t, cardJSON("active"))
	if got := balancePost("GC-ABCD-2345"); got != "/gift-cards/balance?t" {
		t.Errorf("active -> %s", got)
	}
}

func TestBalanceLimitRefusesBeforeLookup(t *testing.T) {
	h, asked := balanceHost(t, cardJSON("active"))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "INSERT INTO tb_meta (key, value, expires_at) VALUES ($1::text, '1'") {
			return `31`, nil
		}
		return inner(c)
	}
	if got := balancePost("GC-ABCD-2345"); got != "/gift-cards/balance?step=limit" || len(*asked) != 0 {
		t.Errorf("%s, %d lookups", got, len(*asked))
	}
}

func TestBalanceHoneypotAndStaleToken(t *testing.T) {
	_, asked := balanceHost(t, cardJSON("active"))
	res, _ := serve(formPost("/gift-cards/balance", "code", "GC-ABCD-2345", "ft", freshToken(), "website", "x"))
	if path, q := loc(res); path != "/gift-cards/balance" || q.Get("step") != "notfound" {
		t.Errorf("honeypot %s %v", path, q)
	}
	res, _ = serve(formPost("/gift-cards/balance", "code", "GC-ABCD-2345", "ft", "1.ab"))
	if path, q := loc(res); path != "/gift-cards/balance" || q.Get("step") != "" {
		t.Errorf("stale %s %v", path, q)
	}
	if len(*asked) != 0 {
		t.Error("a refused form reached the lookup")
	}
}

// loc is the path and query of a 303.
func loc(res sdk.HTTPResponse) (string, url.Values) {
	u, _ := url.Parse(res.Headers["Location"])
	return u.Path, u.Query()
}
