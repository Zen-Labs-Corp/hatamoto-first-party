package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	sdk "hatamoto.dev/sdk"
)

const resultKeyName = "result_key"

// maxTokenLen caps what the verifier looks at.
const maxTokenLen = 120

// cachedKey is the signing key, read once per instance.
var cachedKey []byte

type kvValue struct {
	Found bool   `json:"found"`
	Value string `json:"value"`
}

func readResultKey() ([]byte, error) {
	var out kvValue
	if err := callHost(sdk.FnKVGet, map[string]string{"key": resultKeyName}, &out); err != nil {
		return nil, err
	}
	if !out.Found {
		return nil, nil
	}
	key, err := base64.RawURLEncoding.DecodeString(out.Value)
	if err != nil || len(key) != 32 {
		return nil, errors.New("stored result key is not usable")
	}
	return key, nil
}

// resultKey is the key result links are signed with. The first use creates it;
// kv has no set-if-absent, so after writing it is read back and the stored
// value wins.
func resultKey() ([]byte, error) {
	if cachedKey != nil {
		return cachedKey, nil
	}
	key, err := readResultKey()
	if err != nil {
		return nil, err
	}
	if key == nil {
		fresh := make([]byte, 32)
		if _, err := rand.Read(fresh); err != nil {
			return nil, err
		}
		args := map[string]string{"key": resultKeyName, "value": base64.RawURLEncoding.EncodeToString(fresh)}
		if err := callHost(sdk.FnKVSet, args, nil); err != nil {
			return nil, err
		}
		if key, err = readResultKey(); err != nil {
			return nil, err
		}
		if key == nil {
			return nil, errors.New("result key was not stored")
		}
	}
	cachedKey = key
	return key, nil
}

func tokenMAC(key []byte, msg string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// signResult makes the link token of one match and side.
func signResult(key []byte, matchID, sideID int64, exp time.Time) string {
	msg := strconv.FormatInt(matchID, 10) + "." + strconv.FormatInt(sideID, 10) + "." + strconv.FormatInt(exp.Unix(), 10)
	return msg + "." + tokenMAC(key, msg)
}

type tokenClaim struct {
	MatchID, SideID int64
	Expires         time.Time
}

func positiveInt(s string) (int64, bool) {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

// parseResultToken returns the claim of a token signResult made that has not
// expired. The database check (row exists, side plays in the match) is separate.
func parseResultToken(key []byte, tok string, now time.Time) (tokenClaim, bool) {
	if len(tok) == 0 || len(tok) > maxTokenLen {
		return tokenClaim{}, false
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 4 {
		return tokenClaim{}, false
	}
	matchID, ok1 := positiveInt(parts[0])
	sideID, ok2 := positiveInt(parts[1])
	unix, ok3 := positiveInt(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return tokenClaim{}, false
	}
	want := tokenMAC(key, strings.Join(parts[:3], "."))
	if !hmac.Equal([]byte(parts[3]), []byte(want)) {
		return tokenClaim{}, false
	}
	exp := time.Unix(unix, 0)
	if !now.Before(exp) {
		return tokenClaim{}, false
	}
	return tokenClaim{MatchID: matchID, SideID: sideID, Expires: exp}, true
}

// tokenHash is what fx_result_tokens stores instead of the token.
func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// formToken ties the form of one link to that link.
func formToken(key []byte, tok string) string {
	return tokenMAC(key, "form."+tok)
}

// linkExpiry is 23:59:59 local time on the day days after the kick-off date.
func linkExpiry(kickoff time.Time, loc *time.Location, days int) time.Time {
	y, m, d := kickoff.In(loc).Date()
	return time.Date(y, m, d+days, 23, 59, 59, 0, loc)
}
