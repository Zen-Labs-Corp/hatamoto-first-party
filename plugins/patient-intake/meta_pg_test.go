package main

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestPGPersonKey(t *testing.T) {
	e := openPG(t)
	if hasPersonKey() {
		t.Fatal("hasPersonKey is true before any key exists")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_meta`); n != 0 {
		t.Fatalf("hasPersonKey created a row: %d", n)
	}
	first, err := personKey()
	if err != nil || len(first) != 32 {
		t.Fatalf("personKey = %d bytes, %v", len(first), err)
	}
	second, err := personKey()
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("second personKey differs: %v", err)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_meta WHERE key = 'person-key'`); n != 1 {
		t.Errorf("%d person-key rows, want 1", n)
	}
	if !hasPersonKey() {
		t.Error("hasPersonKey is false after the key was created")
	}
	// The stored value is the sealed text, not the key.
	var stored struct{ V string }
	if err := dbJSON(`SELECT jsonb_build_object('v', value) FROM pti_meta WHERE key = 'person-key'`, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.V == base64.RawURLEncoding.EncodeToString(first) || !strings.HasPrefix(stored.V, "fake-seal:") {
		t.Errorf("stored value is not sealed: %.12q", stored.V)
	}
}
