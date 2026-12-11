package main

import (
	"strings"
	"testing"
	"time"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func TestTokenRoundTrip(t *testing.T) {
	code, err := newCode()
	if err != nil || len(code) != 32 {
		t.Fatalf("newCode = %q, %v", code, err)
	}
	tok := signCode(testKey, kindBooking, code)
	if got, ok := verifyToken(testKey, kindBooking, tok); !ok || got != code {
		t.Fatalf("verify = %q, %v", got, ok)
	}
}

func TestTokenRefusals(t *testing.T) {
	code := strings.Repeat("ab", 16)
	tok := signCode(testKey, kindBooking, code)
	flip := tok[:len(tok)-1] + "0"
	if flip == tok {
		flip = tok[:len(tok)-1] + "1"
	}
	cases := map[string]string{
		"tampered":   flip,
		"other kind": signCode(testKey, kindICS, code),
		"hold kind":  signCode(testKey, kindHold, code),
		"uppercase":  strings.ToUpper(tok),
		"short":      tok[:len(tok)-1],
		"long":       tok + "0",
		"empty":      "",
		"no dot":     strings.Replace(tok, ".", "0", 1),
	}
	for name, bad := range cases {
		if got, ok := verifyToken(testKey, kindBooking, bad); ok || got != "" {
			t.Errorf("%s: token passed (%q)", name, got)
		}
	}
	if _, ok := verifyToken([]byte("another key another key another!"), kindBooking, tok); ok {
		t.Error("a token passed under another key")
	}
}

func TestTokenFresh(t *testing.T) {
	orig := now
	t.Cleanup(func() { now = orig })
	base := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return base }
	tok := formToken(testKey)
	for _, c := range []struct {
		after time.Duration
		want  bool
	}{{0, false}, {2 * time.Second, false}, {3 * time.Second, true}, {59 * time.Minute, true}, {time.Hour + time.Second, false}} {
		now = func() time.Time { return base.Add(c.after) }
		if got := tokenFresh(testKey, tok); got != c.want {
			t.Errorf("after %v: fresh = %v, want %v", c.after, got, c.want)
		}
	}
	now = func() time.Time { return base.Add(time.Minute) }
	for _, bad := range []string{"", "x", "1.2", tok + "0", "1.zz"} {
		if tokenFresh(testKey, bad) {
			t.Errorf("%q is fresh", bad)
		}
	}
	if tokenFresh([]byte("another key another key another!"), tok) {
		t.Error("a token of another key is fresh")
	}
}

func TestFormTokenUnique(t *testing.T) {
	orig := now
	t.Cleanup(func() { now = orig })
	base := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return base }
	if a, b := formToken(testKey), formToken(testKey); a == b {
		t.Errorf("two tokens of one millisecond are equal: %s", a)
	}
}

func TestHashSecret(t *testing.T) {
	h := hashSecret("abc")
	if len(h) != 64 || h != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("hashSecret = %q", h)
	}
}

func TestHmacSecretSQL(t *testing.T) {
	assertGuardWords(t, hmacInsertSQL)
	assertGuardWords(t, hmacReadSQL)
	h := newFakeHost(t)
	stored := ""
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "INSERT") {
			stored = c.args[1].(string)
			return "null", nil
		}
		return `"` + stored + `"`, nil
	}
	key, err := hmacSecret()
	if err != nil || len(key) != 32 {
		t.Fatalf("hmacSecret = %x, %v", key, err)
	}
	if len(h.dbCalls()) != 2 {
		t.Errorf("%d db calls, want 2 (one insert, one read)", len(h.dbCalls()))
	}
}
