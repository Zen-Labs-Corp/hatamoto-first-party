package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPickerSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlPicker, sqlBindVisitor, sqlSessionVisitor, sqlCounts} {
		assertGuardWords(t, q)
	}
}

// pickerReq is a post to a pick route with an optional session cookie.
func pickerReq(cookie string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: "POST"}
	if cookie != "" {
		r.Cookies = map[string]string{"s": cookie}
	}
	return r
}

// pickerFake answers the picker queries with the gallery row g (merged over a
// live password gallery) and visitor id bound.
func pickerFake(t *testing.T, g map[string]any, bound any) *fakeHost {
	h := newFakeHost(t)
	row := map[string]any{"id": 5, "access": "password", "closed": false, "closes_on": nil, "picks_open": true,
		"pick_limit": 50, "session": true, "preview": false, "visitor": nil}
	for k, v := range g {
		row[k] = v
	}
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlPicker:
			return jsonString(row), nil
		case sqlBindVisitor, sqlSessionVisitor:
			return jsonString(bound), nil
		}
		return "null", nil
	}
	return h
}

// TestResolvePickerRefusals checks which sessions may not write, and that a refusal writes nothing.
func TestResolvePickerRefusals(t *testing.T) {
	tok := strings.Repeat("a", 64)
	cases := []struct {
		name string
		g    map[string]any
		tok  string
		want string
	}{
		{"unknown code", nil, tok, refuseMissing},
		{"closed", map[string]any{"closed": true}, tok, refuseClosed},
		{"preview session", map[string]any{"preview": true}, tok, refusePreview},
		{"door without session", map[string]any{"session": false}, "", refuseDoor},
		{"email door without session", map[string]any{"session": false, "access": "email"}, tok, refuseDoor},
	}
	for _, c := range cases {
		h := pickerFake(t, c.g, 9)
		if c.name == "unknown code" {
			h.answer = func(call) (string, error) { return "null", nil }
		}
		_, got := resolvePicker(pickerReq(c.tok), "abc1234567")
		if got != c.want {
			t.Errorf("%s: refusal %q, want %q", c.name, got, c.want)
		}
		for _, k := range h.calls {
			if k.sql != sqlPicker {
				t.Errorf("%s: wrote with %.60q", c.name, k.sql)
			}
		}
	}
}

// TestResolvePickerSession checks a bound visitor is used as is, a missing one is bound, and a link gallery opens a session.
func TestResolvePickerSession(t *testing.T) {
	tok := strings.Repeat("b", 64)
	h := pickerFake(t, map[string]any{"visitor": 12}, 99)
	p, refusal := resolvePicker(pickerReq(tok), "abc1234567")
	if refusal != "" || p.Visitor != 12 || p.Gallery != 5 || p.Cookie != nil || len(h.calls) != 1 {
		t.Fatalf("bound: %+v %q calls %d", p, refusal, len(h.calls))
	}

	h = pickerFake(t, nil, 31)
	p, refusal = resolvePicker(pickerReq(tok), "abc1234567")
	if refusal != "" || p.Visitor != 31 || p.Cookie != nil || len(h.calls) != 2 || h.calls[1].sql != sqlBindVisitor || h.calls[1].args[0] != tokenHash(tok) {
		t.Fatalf("unbound: %+v %q calls %+v", p, refusal, h.calls)
	}

	// Link gallery, no session: one session write, a fresh cookie, the visitor bound to the new token.
	h = pickerFake(t, map[string]any{"access": "link", "session": false}, 44)
	p, refusal = resolvePicker(pickerReq(tok), "abc1234567")
	if refusal != "" || p.Visitor != 44 || p.Cookie == nil {
		t.Fatalf("link: %+v %q", p, refusal)
	}
	if p.Cookie.Name != "s" || !tokenShape.MatchString(p.Cookie.Value) || p.Cookie.Value == tok || p.Cookie.MaxAge < 1 {
		t.Errorf("cookie = %+v", p.Cookie)
	}
	var writes int
	for _, k := range h.calls {
		if k.sql == sqlSessionUpsert {
			writes++
			if k.args[0] != tokenHash(p.Cookie.Value) {
				t.Error("session stored under another token")
			}
		}
		if k.sql == sqlBindVisitor && k.args[0] != tokenHash(p.Cookie.Value) {
			t.Error("visitor bound to another session")
		}
	}
	if writes != 1 {
		t.Errorf("%d session writes, want 1", writes)
	}
	res := p.reply(see303("/g/abc1234567", nil))
	if len(res.SetCookies) != 1 {
		t.Errorf("reply cookies = %+v", res.SetCookies)
	}
}

// TestResolvePickerBindRace checks the loser of a concurrent bind reads the winner's visitor.
func TestResolvePickerBindRace(t *testing.T) {
	h := pickerFake(t, nil, nil)
	reads := 0
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlPicker:
			return `{"id":5,"access":"password","picks_open":true,"session":true}`, nil
		case sqlSessionVisitor:
			reads++
			return "77", nil
		}
		return "null", nil
	}
	p, refusal := resolvePicker(pickerReq(strings.Repeat("c", 64)), "abc1234567")
	if refusal != "" || p.Visitor != 77 || reads != 1 {
		t.Fatalf("%+v %q reads %d", p, refusal, reads)
	}
}

// jsonString is the JSON text of v.
func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
