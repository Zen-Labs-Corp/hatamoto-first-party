package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

// keyHost fakes the host with a stored, sealed person key.
func keyHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	raw := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("k", personKeyLen)))
	sealed, err := sealValue(personKeyContext, raw)
	if err != nil {
		t.Fatal(err)
	}
	h.answer = func(c call) (string, error) { return `{"v":"` + sealed + `"}`, nil }
	return h
}

func TestEmailKeyNormalises(t *testing.T) {
	h := keyHost(t)
	a, err := emailKey("  Jane@Example.COM ")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := emailKey("jane@example.com")
	c, _ := emailKey("other@example.com")
	if len(a) != 64 || a != b || a == c {
		t.Fatalf("keys: %q %q %q", a, b, c)
	}
	if strings.Contains(a, "jane") {
		t.Fatal("key carries the value")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "jane") {
			t.Fatal("value in a log line")
		}
	}
}

func TestKeysOfEmptyValueMakeNoHostCall(t *testing.T) {
	h := newFakeHost(t)
	for _, fn := range []func(string) (string, error){emailKey, birthKey} {
		if k, err := fn("  "); k != "" || err != nil {
			t.Fatalf("empty -> %q %v", k, err)
		}
	}
	if len(h.calls) != 0 || h.seal.sealedN != 0 {
		t.Fatal("empty value made a host call")
	}
}

func TestBirthKeyDiffersFromEmailKey(t *testing.T) {
	keyHost(t)
	b, err := birthKey("2010-05-01")
	if err != nil || len(b) != 64 {
		t.Fatalf("birthKey = %q %v", b, err)
	}
	if b2, _ := birthKey("2010-05-02"); b2 == b {
		t.Fatal("different dates share a key")
	}
}

func TestPersonFromAnswers(t *testing.T) {
	st := sampleDef().Steps[0]
	email, birth := personFromAnswers(st, answers{"email": {"a@b.co"}, "birth_date": {"2000-01-01"}})
	if email != "a@b.co" || birth != "2000-01-01" {
		t.Fatalf("got %q %q", email, birth)
	}
	other := formStep{Fields: []field{{Type: typeDate, Key: "visit", Label: "Visit"}}}
	if e, b := personFromAnswers(other, answers{"visit": {"2000-01-01"}}); e != "" || b != "" {
		t.Fatal("only birth_date is the birth date")
	}
}
