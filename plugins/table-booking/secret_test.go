package main

import (
	"strings"
	"testing"
	"time"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

// TestTokensDomainSeparated: the calendar token cannot pass as the manage
// secret, and the hash at rest differs per kind.
func TestTokensDomainSeparated(t *testing.T) {
	secret, err := newSecret()
	if err != nil || !tokenRe.MatchString(secret) {
		t.Fatalf("secret = %q, %v", secret, err)
	}
	ics := icsToken(testKey, secret)
	if !tokenRe.MatchString(ics) || ics == secret || strings.Contains(ics, secret[:8]) {
		t.Errorf("ics token = %q", ics)
	}
	if atRest(testKey, "manage", secret) == atRest(testKey, "ics", secret) {
		t.Error("manage and ics hashes of one value are equal")
	}
	if atRest(testKey, "manage", ics) == atRest(testKey, "manage", secret) || atRest(testKey, "manage", secret) == secret {
		t.Error("hash at rest is not a hash of the manage secret")
	}
	if atRest(testKey, "manage", secret) == atRest([]byte("another key another key another!"), "manage", secret) {
		t.Error("hash does not depend on the key")
	}
	for _, bad := range []string{"", strings.ToUpper(secret), secret + "0", secret[:31], strings.Repeat("g", 32), secret + "." + secret} {
		if tokenRe.MatchString(bad) {
			t.Errorf("%q passes the token shape", bad)
		}
	}
}

func TestFormTokenAge(t *testing.T) {
	at := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	setNow(t, at)
	tok := formToken(testKey)
	if tokenFresh(testKey, tok) {
		t.Error("a token passed in the same instant")
	}
	for _, tc := range []struct {
		age  time.Duration
		want bool
	}{{2 * time.Second, false}, {3 * time.Second, true}, {time.Hour, true}, {time.Hour + time.Second, false}} {
		now = func() time.Time { return at.Add(tc.age) }
		if got := tokenFresh(testKey, tok); got != tc.want {
			t.Errorf("age %v: fresh = %v, want %v", tc.age, got, tc.want)
		}
	}
	now = func() time.Time { return at.Add(time.Minute) }
	for _, bad := range []string{"", "x", tok + "0", "1." + strings.SplitN(tok, ".", 2)[1], strings.SplitN(tok, ".", 2)[0] + ".zz"} {
		if tokenFresh(testKey, bad) {
			t.Errorf("%q passed", bad)
		}
	}
	if tokenFresh([]byte("another key another key another!"), tok) {
		t.Error("a token passed under another key")
	}
}

func TestHmacKeyReadsOnceAndRetries(t *testing.T) {
	h := newFakeHost(t)
	stored := ""
	h.answer = func(c call) (string, error) {
		if len(h.calls) == 1 {
			return `null`, nil // a competing first insert is not visible yet
		}
		stored = c.args[1].(string)
		return `"` + stored + `"`, nil
	}
	k, err := hmacKey()
	if err != nil || len(k) != 32 || len(h.calls) != 2 {
		t.Fatalf("key = %x, %v, %d calls", k, err, len(h.calls))
	}
	k2, _ := hmacKey()
	if string(k2) != string(k) || len(h.calls) != 2 {
		t.Errorf("the key was read again: %d calls", len(h.calls))
	}
	assertGuardWords(t, h.calls[0].sql)
}

func TestConsumeFormToken(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `true`, nil }
	first, err := consumeFormToken("1700000000000.abcd")
	if err != nil || !first {
		t.Fatalf("first = %v, %v", first, err)
	}
	if h.calls[0].args[0] != "ft:abcd" {
		t.Errorf("args = %v", h.calls[0].args)
	}
	if first, _ := consumeFormToken("nodot"); first {
		t.Error("a token without a dot was consumed")
	}
}
