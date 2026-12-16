package main

import (
	"strings"
	"testing"
)

func TestNewGiftCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		c, err := newGiftCode()
		if err != nil || len(c) != giftCodeLen {
			t.Fatalf("code = %q, %v", c, err)
		}
		if strings.ContainsAny(c, "ILOU") || strings.Trim(c, crockford) != "" {
			t.Fatalf("code %q has a character outside the alphabet", c)
		}
		if seen[c] {
			t.Fatalf("duplicate code %q in 1000", c)
		}
		seen[c] = true
	}
}

func TestFormatCode(t *testing.T) {
	if got := formatCode("MAREA", "7Q4K2XPD"); got != "MAREA-7Q4K-2XPD" {
		t.Errorf("formatCode = %q", got)
	}
}

func TestNormalise(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"7Q4K-2XPD", "7Q4K2XPD"},
		{"7q4k-2xpd", "7Q4K2XPD"},
		{" 7q4k 2xpd ", "7Q4K2XPD"},
		{"7Q4K2XPD", "7Q4K2XPD"},
		{"MAREA-7Q4K-2XPD", "7Q4K2XPD"},
		{"marea-7q4k-2xpd", "7Q4K2XPD"},
		{"GC-7Q4K2XPD", "7Q4K2XPD"},
		{"GC 7Q4K-2XPD", ""},
		{"o1l1-0I1L", "01110111"},
		{"7Q4K-2XP", ""},
		{"7Q4K-2XPDA", ""},
		{"7Q4K-2XPU", ""},
		{"7Q4K-2XP!", ""},
		{"G!-7Q4K-2XPD", ""},
		{"7Q4K-2XPÄ", ""},
		{"", ""},
		{"GC7Q4K2XPD", ""},
		{strings.Repeat("A", 41), ""},
	} {
		if got := normaliseCode(c.in); got != c.want {
			t.Errorf("normaliseCode(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestCodeHashDomains: a code hash never equals the hash of the same text as
// another kind of secret, and the prefix is not part of it.
func TestCodeHashDomains(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	a, b, c := codeHash(key, "7Q4K2XPD"), atRest(key, "manage", "7Q4K2XPD"), giftTokenHash(key, "7Q4K2XPD")
	if a == b || a == c || b == c {
		t.Errorf("hash domains collide: %s %s %s", a, b, c)
	}
	if codeHash(key, normaliseCode("GC-7Q4K-2XPD")) != codeHash(key, normaliseCode("MAREA-7Q4K-2XPD")) {
		t.Error("the prefix changes the hash")
	}
}

func TestGiftPairSealRoundTrip(t *testing.T) {
	h := newFakeHost(t)
	sealed, err := sealGiftPair(12, "tok123", "GC-7Q4K-2XPD")
	if err != nil || sealed == "" {
		t.Fatalf("sealGiftPair = %q, %v", sealed, err)
	}
	tok, code, ok := openGiftPair(12, sealed)
	if !ok || tok != "tok123" || code != "GC-7Q4K-2XPD" {
		t.Errorf("openGiftPair = %q %q %v", tok, code, ok)
	}
	if _, _, ok := openGiftPair(13, sealed); ok {
		t.Error("a pair sealed for another card opened")
	}
	if _, _, ok := openGiftPair(12, ""); ok {
		t.Error("an empty pair opened")
	}
	h.sealOff = true
	if _, err := sealGiftPair(12, "tok123", "GC-7Q4K-2XPD"); err == nil {
		t.Error("sealed with sealing off")
	}
	if _, _, ok := openGiftPair(12, sealed); ok {
		t.Error("opened with sealing off")
	}
}
