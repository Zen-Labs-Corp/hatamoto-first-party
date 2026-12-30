package main

import (
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func fixedClock(t *testing.T, at time.Time) {
	t.Helper()
	old := clock
	t.Cleanup(func() { clock = old })
	clock = func() time.Time { return at }
}

func tokenIssuedAgo(age time.Duration) string {
	issued := strconv.FormatInt(clock().Add(-age).UnixMilli(), 10)
	return issued + "." + mac(testKey, "form", issued)
}

func TestFormTokenAgeEdges(t *testing.T) {
	fixedClock(t, time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	for _, c := range []struct {
		age  time.Duration
		want bool
	}{
		{2999 * time.Millisecond, false},
		{3 * time.Second, true},
		{24 * time.Hour, true},
		{24*time.Hour + time.Millisecond, false},
	} {
		if got := tokenFresh(testKey, tokenIssuedAgo(c.age)); got != c.want {
			t.Errorf("tokenFresh at age %v = %v, want %v", c.age, got, c.want)
		}
	}
	if tok := formToken(testKey); tokenFresh(testKey, tok) {
		t.Error("a token issued now is not yet old enough")
	}
}

func TestFormTokenForged(t *testing.T) {
	fixedClock(t, time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	tok := tokenIssuedAgo(time.Minute)
	forged := tok[:len(tok)-1] + "0"
	if tok[len(tok)-1] == '0' {
		forged = tok[:len(tok)-1] + "1"
	}
	for _, bad := range []string{forged, "nodot", ".", "1." + strings.Repeat("a", 64), "x.zz"} {
		if signed, _ := formTokenCheck(testKey, bad); signed {
			t.Errorf("forged token %q reported signed", bad)
		}
		if tokenFresh(testKey, bad) {
			t.Errorf("forged token %q is fresh", bad)
		}
	}
	if signed, age := formTokenCheck(testKey, tok); !signed || age != time.Minute {
		t.Errorf("genuine token = %v, %v", signed, age)
	}
	if tokenFresh([]byte("another key another key another!"), tok) {
		t.Error("a token signed with another key is fresh")
	}
}

func TestConsumeFormTokenIsSingleUse(t *testing.T) {
	fixedClock(t, time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	used := map[string]bool{}
	var gotArgs []any
	callHost = func(fn string, args, out any) error {
		if fn != "db.query" {
			t.Fatalf("unexpected host call %q", fn)
		}
		a := args.(map[string]any)["args"].([]any)
		gotArgs = a
		first := !used[a[0].(string)]
		used[a[0].(string)] = true
		return fakeCell(out, strconv.FormatBool(first))
	}
	tok := tokenIssuedAgo(time.Minute)
	if first, err := consumeFormToken(tok); err != nil || !first {
		t.Fatalf("first use = %v, %v", first, err)
	}
	if first, err := consumeFormToken(tok); err != nil || first {
		t.Fatalf("second use = %v, %v", first, err)
	}
	if !strings.HasPrefix(gotArgs[0].(string), "ft:") || gotArgs[1] != "2027-02-01T12:00:00Z" || gotArgs[2] != 86400 {
		t.Errorf("args = %v", gotArgs)
	}
	if first, _ := consumeFormToken("nodot"); first {
		t.Error("a token without a signature was consumed")
	}
	callHost = func(string, any, any) error { return errors.New("down") }
	if _, err := consumeFormToken(tok); err == nil {
		t.Error("a host error must be returned")
	}
}

func TestHMACKeyInsertOrRead(t *testing.T) {
	keyCache = nil
	t.Cleanup(func() { keyCache = nil })
	stored := strings.Repeat("ab", 32)
	calls := 0
	callHost = func(fn string, args, out any) error {
		calls++
		if calls == 1 { // lost the first insert: the snapshot saw nothing
			return fakeCell(out, `null`)
		}
		return fakeCell(out, `"`+stored+`"`)
	}
	key, err := hmacKey()
	if err != nil || hex.EncodeToString(key) != stored || calls != 2 {
		t.Fatalf("key = %x, %v after %d calls", key, err, calls)
	}
	if _, err := hmacKey(); err != nil || calls != 2 {
		t.Errorf("the key is cached: %v after %d calls", err, calls)
	}
	keyCache = nil
	callHost = func(_ string, _, out any) error { return fakeCell(out, `"zz"`) }
	if _, err := hmacKey(); err == nil {
		t.Error("an unusable stored key must fail")
	}
}

func TestEditToken(t *testing.T) {
	a, err := newEditToken()
	b, _ := newEditToken()
	if err != nil || !editTokenRe.MatchString(a) || a == b {
		t.Errorf("tokens = %q, %q (%v)", a, b, err)
	}
	// SHA-256 of "abc".
	if got := tokenHashHex("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("hash = %s", got)
	}
}

// Two pages opened in the same millisecond must not share a token: the second
// post would be answered "expired".
func TestFormTokensOfOneMillisecondDiffer(t *testing.T) {
	fixedClock(t, time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		tok := formToken(testKey)
		if seen[tok] {
			t.Fatalf("token %q issued twice in one millisecond", tok)
		}
		seen[tok] = true
	}
}

func TestFormTokenNonceIsSigned(t *testing.T) {
	now := time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)
	fixedClock(t, now.Add(time.Minute))
	issued := strconv.FormatInt(now.UnixMilli(), 10)
	tok := issued + ".0011223344556677." + mac(testKey, "form", issued+".0011223344556677")
	if signed, age := formTokenCheck(testKey, tok); !signed || age != time.Minute {
		t.Errorf("signed %v age %v", signed, age)
	}
	for _, bad := range []string{
		issued + ".0011223344556678." + mac(testKey, "form", issued+".0011223344556677"), // nonce swapped
		issued + ".0011223344556677." + mac(testKey, "form", issued),                     // signature of the old form
		tok + ".x",
	} {
		if signed, _ := formTokenCheck(testKey, bad); signed {
			t.Errorf("%q accepted", bad)
		}
	}
	if signed, _ := formTokenCheck(testKey, tokenIssuedAgo(time.Minute)); !signed {
		t.Error("a token of the earlier form is refused")
	}
}
