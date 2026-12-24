package main

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var hashFormat = regexp.MustCompile(`^\$argon2id\$v=19\$m=8192,t=3,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$`)

// TestSecretHashFormatAndSalt checks the PHC string shape and that the salt differs.
func TestSecretHashFormatAndSalt(t *testing.T) {
	a, err := hashSecret("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := hashSecret("correct horse")
	if !hashFormat.MatchString(a) {
		t.Fatalf("format: %q", a)
	}
	if a == b {
		t.Fatal("two hashes of one secret are equal")
	}
}

// TestSecretVerify checks right and wrong secrets and refused parameters.
func TestSecretVerify(t *testing.T) {
	h, _ := hashSecret("correct horse")
	if !verifySecret(h, "correct horse") || verifySecret(h, "wrong horse") || verifySecret(h, "") {
		t.Fatal("verify gave a wrong answer")
	}
	for name, bad := range map[string]string{
		"memory":           strings.Replace(h, "m=8192", "m=999999", 1),
		"memory-just-over": strings.Replace(h, "m=8192", "m=16385", 1),
		"time":             strings.Replace(h, "t=3", "t=11", 1),
		"threads":          strings.Replace(h, "p=1", "p=2", 1),
		"prefix":           strings.Replace(h, "argon2id", "argon2i", 1),
		"version":          strings.Replace(h, "v=19", "v=16", 1),
		"short":            h[:len(h)-4],
		"garbage":          "not a hash",
		"empty":            "",
	} {
		if verifySecret(bad, "correct horse") {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestSecretPIN checks the PIN rule.
func TestSecretPIN(t *testing.T) {
	if !validPIN("0123") {
		t.Error("0123 refused")
	}
	for _, s := range []string{"123", "12345", "12a4", "١٢٣٤", ""} {
		if validPIN(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

// TestSecretPassword checks the password bounds.
func TestSecretPassword(t *testing.T) {
	for s, want := range map[string]bool{
		"12345": false, "123456": true, "pässwörd": true, strings.Repeat("a", 128): true,
		strings.Repeat("a", 129): false, "abc\x00def": false, "abc\ndef": false, "\xff\xfe\xfd\xfc\xfb\xfa": false,
	} {
		if validPassword(s) != want {
			t.Errorf("validPassword(%q) = %v", s, !want)
		}
	}
}

// TestHashTiming guards against accidentally huge parameters.
func TestHashTiming(t *testing.T) {
	start := time.Now()
	h, err := hashSecret("timing secret")
	if err != nil || !verifySecret(h, "timing secret") {
		t.Fatal("hash/verify failed")
	}
	d := time.Since(start)
	t.Logf("hash+verify: %v", d)
	if d > 2*time.Second {
		t.Fatalf("hash+verify took %v", d)
	}
}
