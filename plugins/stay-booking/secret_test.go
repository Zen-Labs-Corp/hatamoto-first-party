package main

import (
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var hex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)

// metaFake is a one-row stay_meta table. calls counts the database calls.
func metaFake(t *testing.T, key *string, fail bool) (calls *int) {
	t.Helper()
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	calls = new(int)
	callHost = func(fn string, args, out any) error {
		*calls++
		if fail {
			return errors.New("db down")
		}
		a := args.(map[string]any)
		sql := a["sql"].(string)
		if !strings.Contains(sql, "FROM stay_meta") {
			t.Fatalf("unexpected sql %q", sql)
		}
		if sql == hmacSecretSQL {
			if *key == "" {
				*key = a["args"].([]any)[1].(string)
				return jsonInto(`{"rows":[["`+*key+`"]]}`, out)
			}
		}
		return jsonInto(`{"rows":[["`+*key+`"]]}`, out)
	}
	return calls
}

func TestHmacSecretRaceSafe(t *testing.T) {
	var stored string
	metaFake(t, &stored, false)
	a, err := hmacSecret()
	if err != nil || len(a) != 32 {
		t.Fatalf("first: %v %d", err, len(a))
	}
	// A second first request inserts too, but ON CONFLICT keeps the winner.
	b, err := hmacSecret()
	if err != nil || hex.EncodeToString(a) != hex.EncodeToString(b) {
		t.Errorf("the stored key must be read back: %v", err)
	}
	stored = "zz"
	if _, err := hmacSecret(); err == nil {
		t.Error("an unusable stored key must fail")
	}
	metaFake(t, &stored, true)
	if _, err := hmacSecret(); err == nil {
		t.Error("a db failure must fail")
	}
}

func TestSignVerifyRoundTrip(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	code, err := newCode()
	if err != nil || !hex32.MatchString(code) {
		t.Fatalf("code %q %v", code, err)
	}
	tok := signCode(key, kindBooking, code)
	got, ok := verifyToken(key, kindBooking, tok)
	if !ok || got != code {
		t.Errorf("verify = %q %v", got, ok)
	}
	if other, _ := newCode(); other == code {
		t.Error("codes repeat")
	}
}

func TestVerifyRejectsOtherKindAndTamper(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	code := strings.Repeat("ab", 16)
	tok := signCode(key, kindBooking, code)
	if _, ok := verifyToken(key, kindICS, tok); ok {
		t.Error("a booking token passed as ics")
	}
	if _, ok := verifyToken([]byte("another key another key another!"), kindBooking, tok); ok {
		t.Error("a token passed under another key")
	}
	for _, bad := range []string{"", code, tok + "0", strings.Replace(tok, "a", "b", 1), strings.ToUpper(tok), code + "." + strings.Repeat("0", 32)} {
		if _, ok := verifyToken(key, kindBooking, bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestFormTokenFreshness(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	orig := now
	t.Cleanup(func() { now = orig })
	issued := orig()
	now = func() time.Time { return issued }
	tok := formToken(key)
	for _, c := range []struct {
		age  time.Duration
		want bool
	}{{0, false}, {2 * time.Second, false}, {3 * time.Second, true}, {59 * time.Minute, true}, {61 * time.Minute, false}} {
		now = func() time.Time { return issued.Add(c.age) }
		if got := tokenFresh(key, tok); got != c.want {
			t.Errorf("age %v: fresh = %v", c.age, got)
		}
	}
	now = func() time.Time { return issued.Add(time.Minute) }
	ms := strconv.FormatInt(issued.UnixMilli()-1000, 10)
	if tokenFresh(key, ms+"."+strings.SplitN(tok, ".", 2)[1]) {
		t.Error("a token with a changed time passed")
	}
	parts := strings.Split(tok, ".")
	if tokenFresh(key, parts[0]+".0000000000000000."+parts[2]) {
		t.Error("a token with a changed nonce passed")
	}
	if tokenFresh(key, parts[0]+"."+strings.ToUpper(parts[1])+"."+parts[2]) || tokenFresh(key, parts[0]+"."+parts[1]+"00."+parts[2]) {
		t.Error("a token with a malformed nonce passed")
	}
	if tokenFresh([]byte("x"), tok) || tokenFresh(key, "nodot") || tokenFresh(key, ".zz") {
		t.Error("a bad token passed")
	}
}

// Two renders in the same millisecond get different tokens, and each is
// accepted once.
func TestFormTokenUniqueSameInstant(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	orig := now
	t.Cleanup(func() { now = orig })
	issued := orig()
	now = func() time.Time { return issued }
	a, b := formToken(key), formToken(key)
	if a == b {
		t.Fatal("two tokens of the same instant are equal")
	}
	now = func() time.Time { return issued.Add(3 * time.Second) }
	if !tokenFresh(key, a) || !tokenFresh(key, b) {
		t.Error("a fresh token was refused")
	}
	_, _, macA, _ := splitFormToken(a)
	_, _, macB, _ := splitFormToken(b)
	if macA == macB {
		t.Error("the consume key (the signature) is shared")
	}
}

// A token issued before the nonce existed ("<ms>.<mac>") still passes.
func TestFormTokenLegacyAccepted(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	orig := now
	t.Cleanup(func() { now = orig })
	issued := orig()
	issuedMS := strconv.FormatInt(issued.UnixMilli(), 10)
	legacy := issuedMS + "." + tokenMAC(key, issuedMS)
	now = func() time.Time { return issued.Add(10 * time.Second) }
	if !tokenFresh(key, legacy) {
		t.Error("a legacy token was refused")
	}
	now = func() time.Time { return issued.Add(2 * time.Hour) }
	if tokenFresh(key, legacy) {
		t.Error("an old legacy token passed")
	}
}

func TestHmacSecretOneCall(t *testing.T) {
	stored := "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	calls := metaFake(t, &stored, false)
	if _, err := hmacSecret(); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 {
		t.Errorf("database calls = %d, want 1", *calls)
	}
}

// A first request that loses the insert race gets null from the one statement
// and reads the winner's key with a second query.
func TestHmacSecretNullReadsAgain(t *testing.T) {
	winner := "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	calls := 0
	callHost = func(fn string, args, out any) error {
		calls++
		sql := args.(map[string]any)["sql"].(string)
		if sql == hmacSecretSQL {
			return jsonInto(`{"rows":[[null]]}`, out)
		}
		return jsonInto(`{"rows":[["`+winner+`"]]}`, out)
	}
	key, err := hmacSecret()
	if err != nil || hex.EncodeToString(key) != winner || calls != 2 {
		t.Errorf("key %x, err %v, calls %d; want the winner's key in 2 calls", key, err, calls)
	}
}
