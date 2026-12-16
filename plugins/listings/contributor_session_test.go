package main

import (
	"strings"
	"testing"
)

func TestSessionOfIgnoresMissingAndBadCookie(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []map[string]string{nil, {}, {"sid": ""}, {"sid": "short"}, {"sid": strings.Repeat("G", 64)}, {"other": strings.Repeat("a", 64)}} {
		if got := sessionOf(c); got != nil {
			t.Errorf("cookies %v gave %+v", c, got)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("db called for a bad cookie: %+v", h.dbCalls())
	}
}

func TestSessionOfHashesTheCookie(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"id":7,"email":"jo@example.com"}`, nil }
	sid := strings.Repeat("a", 64)
	got := sessionOf(map[string]string{"sid": sid})
	if got == nil || got.ID != 7 || got.Email != "jo@example.com" || got.SidHash != tokenHash(sid) {
		t.Fatalf("session = %+v", got)
	}
	calls := h.dbCalls()
	if len(calls) != 1 || len(calls[0].args) != 1 || calls[0].args[0] != tokenHash(sid) {
		t.Fatalf("calls = %+v", calls)
	}
	if !strings.Contains(calls[0].sql, "expires_at > now()") || strings.Contains(strings.ToUpper(calls[0].sql), "UPDATE") {
		t.Errorf("sql = %s", calls[0].sql)
	}
}

func TestSessionOfDatabaseFailure(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "null", nil }
	if got := sessionOf(map[string]string{"sid": strings.Repeat("a", 64)}); got != nil {
		t.Errorf("session on empty answer = %+v", got)
	}
}

func TestStartSessionStoresOnlyTheHash(t *testing.T) {
	h := newFakeHost(t)
	sid, err := startSession(7, 30)
	if err != nil || !tokenRe.MatchString(sid) {
		t.Fatalf("sid %q %v", sid, err)
	}
	calls := h.dbCalls()
	if len(calls) != 1 || calls[0].args[0] != tokenHash(sid) || calls[0].args[1] != int64(7) && calls[0].args[1] != 7 {
		t.Fatalf("calls = %+v", calls)
	}
	for _, a := range calls[0].args {
		if a == sid {
			t.Error("raw session id sent to the database")
		}
	}
}

func TestSessionCookies(t *testing.T) {
	c := sidCookie("abc", 30)
	if c.Name != "sid" || c.Value != "abc" || c.MaxAge != 30*86400 || c.Path != "/" {
		t.Errorf("cookie = %+v", c)
	}
	if c := clearSID(); c.Name != "sid" || c.Value != "" || c.MaxAge <= 0 {
		t.Errorf("clear = %+v", c)
	}
}
