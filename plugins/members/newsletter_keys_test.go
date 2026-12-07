package main

import (
	"regexp"
	"strings"
	"testing"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func TestSuppressHashKeyedAndCaseFolded(t *testing.T) {
	a := suppressHash(testKey, "A@B.c")
	if b := suppressHash(testKey, "  a@b.c "); a != b {
		t.Fatalf("case or space changed the hash: %s != %s", a, b)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(a) {
		t.Fatalf("not 64 hex: %q", a)
	}
	if strings.Contains(a, "b.c") {
		t.Fatal("hash contains the address")
	}
	if suppressHash([]byte("another key another key another"), "a@b.c") == a {
		t.Fatal("hash does not depend on the key")
	}
	if suppressHash(testKey, "a@b.d") == a {
		t.Fatal("different addresses collide")
	}
}

func TestTokenKinds(t *testing.T) {
	code := "00112233445566778899aabbccddeeff"
	tok := signTok(testKey, kindListUnsub, code)
	if got, ok := verifyTok(testKey, kindListUnsub, tok); !ok || got != code {
		t.Fatalf("own kind: %q %v", got, ok)
	}
	for _, kind := range []string{kindUnsubYes, kindOpen, kindClick(0), kindClick(1)} {
		if _, ok := verifyTok(testKey, kind, tok); ok {
			t.Errorf("a %s token passed as %s", kindListUnsub, kind)
		}
	}
	if _, ok := verifyTok([]byte("another key another key another"), kindListUnsub, tok); ok {
		t.Error("token verified under another key")
	}
	tampered := tok[:len(tok)-1] + map[bool]string{true: "1", false: "0"}[tok[len(tok)-1] == '0']
	for name, bad := range map[string]string{
		"tampered mac": tampered, "other code": "ffeeddccbbaa99887766554433221100" + tok[32:],
		"empty": "", "no mac": code, "junk": "../etc/passwd", "upper": strings.ToUpper(tok),
		"long": tok + "00",
	} {
		if _, ok := verifyTok(testKey, kindListUnsub, bad); ok {
			t.Errorf("%s verified", name)
		}
	}
}

func TestNLKeyCreatedOnceAndStable(t *testing.T) {
	h := newFakeHost(t)
	var stored string
	h.db[sqlKeyInsert] = func(args []any) (string, int64, error) {
		if args[0] != signingKeyName {
			t.Errorf("key name %v", args[0])
		}
		if stored == "" {
			stored = args[1].(string)
		}
		return "", 1, nil
	}
	h.db[sqlKeySelect] = func([]any) (string, int64, error) { return `"` + stored + `"`, 0, nil }
	a, err := nlKey()
	if err != nil || len(a) != 32 {
		t.Fatalf("first: %v %d", err, len(a))
	}
	b, err := nlKey()
	if err != nil || string(a) != string(b) {
		t.Fatalf("second call changed the key: %v", err)
	}
}

func TestNewCode(t *testing.T) {
	a, err := newCode()
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(a) {
		t.Fatalf("%q %v", a, err)
	}
	if b, _ := newCode(); a == b {
		t.Fatal("two codes equal")
	}
}
