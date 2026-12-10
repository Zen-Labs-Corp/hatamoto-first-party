package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var testKey = []byte(strings.Repeat("k", 32))

func TestTokenRoundTrip(t *testing.T) {
	exp := now().Add(icsLifetime)
	tok := signICS(testKey, 42, exp)
	id, expired, ok := verifyICS(testKey, tok)
	if !ok || expired || id != 42 {
		t.Fatalf("id %d expired %v ok %v", id, expired, ok)
	}
	if !icsTokenRe.MatchString(tok) {
		t.Errorf("token %q does not match its own shape", tok)
	}
}

func TestTokenEveryCharacterMatters(t *testing.T) {
	tok := signICS(testKey, 42, now().Add(icsLifetime))
	for i := range tok {
		for _, c := range "0123456789abcdef." {
			if byte(c) == tok[i] {
				continue
			}
			if _, _, ok := verifyICS(testKey, tok[:i]+string(c)+tok[i+1:]); ok {
				t.Fatalf("a token changed at %d to %q still verifies", i, c)
			}
		}
	}
}

func TestTokenWrongKeyOrKind(t *testing.T) {
	tok := signICS(testKey, 42, now().Add(icsLifetime))
	if _, _, ok := verifyICS([]byte(strings.Repeat("x", 32)), tok); ok {
		t.Error("another key verifies")
	}
	// A MAC made for another kind of token does not verify.
	i, e := "42", "1800000000"
	m := hmac.New(sha256.New, testKey)
	m.Write([]byte("booking:" + i + "." + e))
	forged := i + "." + e + "." + hex.EncodeToString(m.Sum(nil))[:32]
	if _, _, ok := verifyICS(testKey, forged); ok {
		t.Error("another kind verifies")
	}
}

func TestTokenExpiry(t *testing.T) {
	exp := now().Add(-time.Second)
	id, expired, ok := verifyICS(testKey, signICS(testKey, 7, exp))
	if !ok || !expired || id != 7 {
		t.Errorf("id %d expired %v ok %v", id, expired, ok)
	}
	// A forged later expiry keeps the old MAC and fails before expiry is read.
	tok := signICS(testKey, 7, exp)
	parts := strings.Split(tok, ".")
	forged := parts[0] + ".9999999999." + parts[2]
	if _, expired, ok := verifyICS(testKey, forged); ok || expired {
		t.Errorf("forged expiry: expired %v ok %v", expired, ok)
	}
}

func TestTokenShape(t *testing.T) {
	mac := strings.Repeat("a", 32)
	for tok, want := range map[string]bool{
		"1.2." + mac:                     true,
		"01.2." + mac:                    false,
		"1.02." + mac:                    false,
		"1.2.3." + mac:                   false,
		"1.2." + strings.ToUpper(mac):    false,
		"1.2." + mac[:31]:                false,
		"1.2." + mac + "0":               false,
		"1234567890123456789.2." + mac:   true,
		"12345678901234567890.2." + mac:  false,
		"1.1234567890123." + mac:         false,
		"":                               false,
		"a.2." + mac:                     false,
		"1.2." + mac + "\n":              false,
		"1.2." + strings.Repeat("g", 32): false,
		"9223372036854775808.2." + mac:   true, // shape only; ParseInt refuses it
		"1.2." + strings.Repeat("0", 32): true,
	} {
		if icsTokenRe.MatchString(tok) != want {
			t.Errorf("%q: want %v", tok, want)
		}
	}
	if _, _, ok := verifyICS(testKey, "9223372036854775808.2."+icsMAC(testKey, "9223372036854775808", "2")); ok {
		t.Error("an id past int64 verifies")
	}
}

func TestHmacSecretReused(t *testing.T) {
	h := newFakeHost(t)
	h.kv[keyHMAC] = []byte(`"` + strings.Repeat("ab", 32) + `"`)
	key, err := hmacSecret()
	if err != nil || len(key) != 32 {
		t.Fatalf("key %d err %v", len(key), err)
	}
	for _, c := range h.kvCalls {
		if c.fn == sdk.FnKVSet {
			t.Error("kv.set for an existing key")
		}
	}
}

func TestHmacSecretCreated(t *testing.T) {
	h := newFakeHost(t)
	key, err := hmacSecret()
	if err != nil || len(key) != 32 {
		t.Fatalf("key %d err %v", len(key), err)
	}
	sets := 0
	for _, c := range h.kvCalls {
		if c.fn == sdk.FnKVSet {
			sets++
		}
	}
	stored := strings.Trim(string(h.kv[keyHMAC]), `"`)
	if sets != 1 || len(stored) != 64 {
		t.Errorf("sets %d stored %q", sets, stored)
	}
	// The read-back value is the one used.
	again, _ := hmacSecret()
	if string(again) != string(key) {
		t.Error("second read differs")
	}
}

func TestHmacSecretMalformedAndFailing(t *testing.T) {
	h := newFakeHost(t)
	for _, v := range []string{`"abcd"`, `"` + strings.Repeat("zz", 32) + `"`, `7`} {
		h.kv[keyHMAC] = []byte(v)
		if _, err := hmacSecret(); err == nil {
			t.Errorf("%s accepted", v)
		}
	}
	failKV(t)
	if _, err := hmacSecret(); err == nil {
		t.Error("kv.get error not reported")
	}
}

// failKV makes kv.get fail.
func failKV(t *testing.T) {
	t.Helper()
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnKVGet {
			return errors.New("kv down")
		}
		return inner(fn, args, out)
	}
}
