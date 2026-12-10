package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func clockAt(t *testing.T, at time.Time) {
	t.Helper()
	orig := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = orig })
}

func TestFormTokenAge(t *testing.T) {
	issued := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	clockAt(t, issued)
	tok := formToken(testKey)
	for _, tc := range []struct {
		name   string
		age    time.Duration
		min    time.Duration
		tok    string
		wantOK bool
	}{
		{"too fast", time.Second, 2 * time.Second, tok, false},
		{"fast enough", 2 * time.Second, 2 * time.Second, tok, true},
		{"no minimum", 0, 0, tok, true},
		{"too old", 2*time.Hour + time.Second, 0, tok, false},
		{"oldest", 2 * time.Hour, 0, tok, true},
		{"tampered mac", time.Second, 0, tok[:len(tok)-1] + "x", false},
		{"tampered time", time.Second, 0, "1." + tok[strings.Index(tok, ".")+1:], false},
		{"no dot", time.Second, 0, "abc", false},
		{"empty", time.Second, 0, "", false},
	} {
		now = func() time.Time { return issued.Add(tc.age) }
		if got := tokenFresh(testKey, tc.tok, tc.min); got != tc.wantOK {
			t.Errorf("%s: tokenFresh = %v, want %v", tc.name, got, tc.wantOK)
		}
	}
	now = func() time.Time { return issued.Add(time.Minute) }
	if tokenFresh([]byte("another key another key another!"), tok, 0) {
		t.Error("a token of another key was accepted")
	}
	now = func() time.Time { return issued.Add(-time.Minute) }
	if tokenFresh(testKey, tok, 0) {
		t.Error("a token from the future was accepted")
	}
}

func TestSignIDRoundTrip(t *testing.T) {
	tok := signID(testKey, "ics", 42)
	if id, ok := verifyID(testKey, "ics", tok); !ok || id != 42 {
		t.Errorf("verifyID = %d %v", id, ok)
	}
	if _, ok := verifyID(testKey, "other", tok); ok {
		t.Error("a token of another kind was accepted")
	}
	for _, bad := range []string{"", "42", "42.", "42.zz", "0." + strings.Repeat("0", 32), "-1." + strings.Repeat("a", 32), tok + "0", "43" + tok[2:]} {
		if _, ok := verifyID(testKey, "ics", bad); ok {
			t.Errorf("verifyID accepted %q", bad)
		}
	}
}

func TestCsrfPerSession(t *testing.T) {
	a, b := csrfFor(testKey, hashToken("one")), csrfFor(testKey, hashToken("two"))
	if len(a) != 32 || a == b || a != csrfFor(testKey, hashToken("one")) {
		t.Errorf("csrf values %q %q", a, b)
	}
	if csrfFor([]byte("another key another key another!"), hashToken("one")) == a {
		t.Error("csrf does not depend on the key")
	}
}

func TestSigningKeyCached(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `"` + strings.Repeat("ab", 32) + `"`, nil }
	withBookHost(t)
	key, err := signingKey()
	if err != nil || len(key) != 32 {
		t.Fatalf("signingKey = %x, %v", key, err)
	}
	if len(h.calls) != 2 || !strings.Contains(h.calls[0].sql, "INSERT INTO cb_meta") || !strings.Contains(h.calls[1].sql, "SELECT") {
		t.Fatalf("calls = %+v, want one INSERT and one SELECT", h.calls)
	}
	if _, err := signingKey(); err != nil || len(h.calls) != 2 {
		t.Errorf("second call: err %v, %d host calls", err, len(h.calls))
	}
}

func TestSigningKeyErrorsAreNotCached(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	withBookHost(t)
	if _, err := signingKey(); err == nil {
		t.Fatal("want an error")
	}
	h.answer = func(c call) (string, error) { return `"nothex"`, nil }
	if _, err := signingKey(); err == nil {
		t.Error("an unusable stored key was accepted")
	}
}
