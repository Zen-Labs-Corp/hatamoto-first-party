package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestNewTokenShapeAndHash(t *testing.T) {
	a, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newToken()
	if !tokenRe.MatchString(a) || a == b {
		t.Fatalf("tokens %q %q", a, b)
	}
	h := tokenHash(a)
	if len(h) != 64 || h == a || h != tokenHash(a) || h == tokenHash(b) {
		t.Errorf("hash %q", h)
	}
	for _, bad := range []string{"", strings.ToUpper(a), a[:63], a + "0", strings.Repeat("g", 64)} {
		if tokenRe.MatchString(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestKeyedHashDomains(t *testing.T) {
	if keyedHash(testKey, "addr", "x") == keyedHash(testKey, "net", "x") {
		t.Error("domains collide")
	}
	if keyedHash(testKey, "addr", "x") == keyedHash([]byte("another key another key another!"), "addr", "x") {
		t.Error("key ignored")
	}
	if emailHash(testKey, "Jo@Example.com") != emailHash(testKey, "jo@example.com") {
		t.Error("email hash is case sensitive")
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(emailHash(testKey, "jo@example.com")) {
		t.Error("email hash shape")
	}
}

func TestSignVerifyFilters(t *testing.T) {
	raw := []byte(`{"v":1,"path":"/buy"}`)
	s := signFilters(testKey, raw)
	got, ok := verifyFilters(testKey, s)
	if !ok || string(got) != string(raw) {
		t.Fatalf("round trip: %q %v", got, ok)
	}
	if _, ok := verifyFilters([]byte("another key another key another!"), s); ok {
		t.Error("other key accepted")
	}
	for i := range s {
		flipped := []byte(s)
		if flipped[i] == 'A' {
			flipped[i] = 'B'
		} else {
			flipped[i] = 'A'
		}
		if _, ok := verifyFilters(testKey, string(flipped)); ok && string(flipped) != s {
			t.Fatalf("flipped byte %d accepted", i)
		}
	}
	big := signFilters(testKey, make([]byte, maxFilterBytes+1))
	if _, ok := verifyFilters(testKey, big); ok {
		t.Error("oversize accepted")
	}
	if _, ok := verifyFilters(testKey, signFilters(testKey, make([]byte, maxFilterBytes))); !ok {
		t.Error("limit size refused")
	}
	dot := strings.IndexByte(s, '.')
	for _, bad := range []string{"", ".", s[:dot], s[:dot] + ".", s[:dot] + "." + strings.Repeat("z", 32), s + "0", s[:dot] + "." + strings.ToUpper(s[dot+1:])} {
		if _, ok := verifyFilters(testKey, bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestMaskEmail(t *testing.T) {
	for in, want := range map[string]string{
		"jo@example.com": "j***@example.com", "élan@example.com": "é***@example.com", "bad": "***", "@x": "***", "": "***",
	} {
		if got := maskEmail(in); got != want {
			t.Errorf("maskEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMailboxHashIgnoresPlusTags(t *testing.T) {
	base := mailboxHash(testKey, "jo@example.com")
	for _, e := range []string{"jo+a@example.com", "Jo+b+c@Example.com", "JO@example.com"} {
		if mailboxHash(testKey, e) != base {
			t.Errorf("%s hashes apart from jo@example.com", e)
		}
	}
	if mailboxHash(testKey, "jo@example.com") != emailHash(testKey, "jo@example.com") {
		t.Error("an address without a tag changed its hash")
	}
	for _, e := range []string{"joe@example.com", "jo@example.org", "+a@example.com"} {
		if mailboxHash(testKey, e) == base {
			t.Errorf("%s shares the hash of jo@example.com", e)
		}
	}
}
