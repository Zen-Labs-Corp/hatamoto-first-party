package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestSealContext(t *testing.T) {
	for _, c := range []struct {
		kind string
		id   int64
		key  string
		want string
	}{
		{"person", 7, "medical", "person:7:medical"},
		{"member", 12, "allergy", "member:12:allergy"},
	} {
		got := sealContext(c.kind, c.id, c.key)
		if got != c.want || !sdk.ValidSealContext(got) {
			t.Errorf("sealContext = %q (valid %v), want %q", got, sdk.ValidSealContext(got), c.want)
		}
	}
}

func TestSealRoundTrip(t *testing.T) {
	h := newFakeHost(t)
	ctx := sealContext("person", 3, "medical")
	sealed, err := sealValue("asthma, inhaler in bag", ctx)
	if err != nil || sealed == "" || sealed == "asthma, inhaler in bag" {
		t.Fatalf("sealed %q, %v", sealed, err)
	}
	if got, ok := openValue(sealed, ctx); !ok || got != "asthma, inhaler in bag" {
		t.Errorf("open = %q, %v", got, ok)
	}
	if _, ok := openValue(sealed, sealContext("person", 4, "medical")); ok {
		t.Error("another person's context opened the value")
	}
	if _, ok := openValue(sealed, sealContext("person", 3, "emergency")); ok {
		t.Error("another field's context opened the value")
	}
	if len(h.seals) != 1 || h.seals[0].Context != ctx {
		t.Errorf("seal calls %v", h.seals)
	}
}

func TestSealEmptyAndRefused(t *testing.T) {
	h := newFakeHost(t)
	before := len(h.calls)
	if s, err := sealValue("", sealContext("person", 1, "medical")); s != "" || err != nil {
		t.Errorf("empty plaintext: %q, %v", s, err)
	}
	if _, ok := openValue("", sealContext("person", 1, "medical")); ok {
		t.Error("empty sealed text opened")
	}
	if len(h.calls) != before {
		t.Error("empty values made a host call")
	}
	if _, err := sealValue("x", strings.Repeat("a", 200)); err == nil {
		t.Error("an invalid context was sealed")
	}
	if _, err := sealValue(strings.Repeat("x", sdk.MaxSealPlaintextBytes+1), sealContext("person", 1, "medical")); err == nil {
		t.Error("an oversized value was sealed")
	}
}

func TestSealUnavailable(t *testing.T) {
	h := newFakeHost(t)
	ctx := sealContext("person", 1, "medical")
	sealed, err := sealValue("note", ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.sealOff = true
	if _, ok := openValue(sealed, ctx); ok {
		t.Error("opened while sealing is off")
	}
	_, err = sealValue("secret-sentinel", ctx)
	if err == nil {
		t.Fatal("sealed while sealing is off")
	}
	if strings.Contains(err.Error(), "secret-sentinel") {
		t.Errorf("error holds the plaintext: %v", err)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "secret-sentinel") || strings.Contains(l, "note") {
			t.Errorf("log holds a value: %q", l)
		}
	}
}
