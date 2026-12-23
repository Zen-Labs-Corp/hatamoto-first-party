package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestNewGiftCode(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		c, err := newGiftCode()
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := normaliseGiftCode(c); !ok || n != c {
			t.Fatalf("code %q is not 16 alphabet symbols", c)
		}
		if seen[c] {
			t.Fatalf("duplicate code %q", c)
		}
		seen[c] = true
	}
}

func TestGiftCodeBitReader(t *testing.T) {
	cases := []struct {
		in   []byte
		want string
	}{
		{make([]byte, 10), "0000000000000000"},
		{[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, "ZZZZZZZZZZZZZZZZ"},
		{[]byte{0x00, 0x44, 0x32, 0x14, 0xc7, 0x42, 0x54, 0xb6, 0x35, 0xcf}, "0123456789ABCDEF"},
		{[]byte{0x84, 0x21, 0x08, 0x42, 0x10, 0x84, 0x21, 0x08, 0x42, 0x10}, "GGGGGGGGGGGGGGGG"},
	}
	for _, c := range cases {
		if got := giftCodeFromBytes(c.in); got != c.want {
			t.Errorf("giftCodeFromBytes(%x) = %q, want %q", c.in, got, c.want)
		}
	}
	// Every symbol is reachable: five bits each, one symbol set to its index.
	var all strings.Builder
	for i := range 32 {
		b := make([]byte, 10)
		b[0] = byte(i) << 3
		all.WriteByte(giftCodeFromBytes(b)[0])
	}
	if all.String() != giftAlphabet {
		t.Errorf("first symbols = %q, want the alphabet", all.String())
	}
}

func TestNormaliseGiftCode(t *testing.T) {
	if got, ok := normaliseGiftCode(" k7qm-2xrp 9wda-4hte "); !ok || got != "K7QM2XRP9WDA4HTE" {
		t.Errorf("got %q, %v", got, ok)
	}
	for _, in := range []string{"K7QM2XRP9WDA4HTI", "K7QM2XRP9WDA4HT", "K7QM2XRP9WDA4HTEE", "K7QM2XRP9WDA4HTL", "K7QM2XRP9WDA4HTO", "K7QM2XRP9WDA4HTU", "", strings.Repeat("A", 65)} {
		if got, ok := normaliseGiftCode(in); ok {
			t.Errorf("normaliseGiftCode(%q) = %q, want refused", in, got)
		}
	}
}

func TestGiftCodeForms(t *testing.T) {
	const code = "K7QM2XRP9WDA4HTE"
	sum := sha256.Sum256([]byte(code))
	if giftHash(code) != hex.EncodeToString(sum[:]) {
		t.Error("giftHash is not the sha-256 hex")
	}
	if giftLast4(code) != "4HTE" {
		t.Errorf("last4 %q", giftLast4(code))
	}
	if giftGroups(code) != "K7QM-2XRP-9WDA-4HTE" {
		t.Errorf("groups %q", giftGroups(code))
	}
}
