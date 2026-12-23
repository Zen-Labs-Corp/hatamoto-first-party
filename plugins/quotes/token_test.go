package main

import (
	"regexp"
	"testing"
)

func TestTokenShapeAndHash(t *testing.T) {
	a, b := newToken(), newToken()
	if a == b || len(a) != tokenLen || !validTokenShape(a) {
		t.Fatalf("tokens %q %q", a, b)
	}
	if h := hashToken(a); !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(h) || h == a {
		t.Errorf("hash = %q", h)
	}
	if hashToken("abc") != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Error("hashToken is not SHA-256 hex")
	}
	if !ctEq(a, a) || ctEq(a, b) {
		t.Error("ctEq")
	}
	for _, bad := range []string{"", "short", a + "x", a[:42] + "+", a[:42] + " "} {
		if validTokenShape(bad) {
			t.Errorf("shape accepted %q", bad)
		}
	}
}
