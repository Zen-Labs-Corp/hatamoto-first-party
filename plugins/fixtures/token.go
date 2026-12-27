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

const (
	sqlResultKeyGet = `SELECT to_jsonb(value) FROM fx_secrets WHERE name = $1::text`
	// sqlResultKey stores the candidate unless a key exists and returns the stored one: the database picks
	// one winner for every instance.
	sqlResultKey = `WITH i AS (INSERT INTO fx_secrets (name, value) VALUES ($1::text, $2::text) ` +
		`ON CONFLICT (name) DO NOTHING RETURNING value) ` +
		`SELECT to_jsonb(v) FROM (SELECT value AS v FROM i UNION ALL SELECT value FROM fx_secrets WHERE name = $1::text) x LIMIT 1`
)

func decodeResultKey(stored string) ([]byte, error) {
	key, err := base64.RawURLEncoding.DecodeString(stored)
	if err != nil || len(key) != 32 {
		return nil, errors.New("stored result key is not usable")
	}
	return key, nil
}

// resultKey is the key result links are signed with. The database holds it, so
// every instance signs with the same one. The first use stores a candidate:
// the key 0.1.1 kept in kv when there is one (links already mailed stay valid),
// else a fresh one. A concurrent first use ends with one winner.
func resultKey() ([]byte, error) {
	if cachedKey != nil {
		return cachedKey, nil
	}
	var stored string
	err := dbJSON(sqlResultKeyGet, &stored, resultKeyName)
	if errors.Is(err, errNoRows) {
		stored, err = storeResultKey()
	}
	if err != nil {
		return nil, err
	}
	key, err := decodeResultKey(stored)
	if err != nil {
		return nil, err
	}
	cachedKey = key
	return key, nil
}

// storeResultKey inserts the candidate key unless one exists and returns the stored value.
func storeResultKey() (string, error) {
	cand, err := readResultKey()
	if err != nil { // kv failed: a fresh key would break mailed links; the next call retries
		return "", err
	}
	if cand == nil { // kv answered found:false: start with a fresh key
		cand = make([]byte, 32)
		if _, err := rand.Read(cand); err != nil {
			return "", err
		}
	}
	enc := base64.RawURLEncoding.EncodeToString(cand)
	var stored string
	err = dbJSON(sqlResultKey, &stored, resultKeyName, enc)
	if errors.Is(err, errNoRows) { // a concurrent insert committed between the two reads
		err = dbJSON(sqlResultKey, &stored, resultKeyName, enc)
	}
	return stored, err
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

func tokenID(s string) (int64, bool) {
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
	matchID, ok1 := tokenID(parts[0])
	sideID, ok2 := tokenID(parts[1])
	unix, ok3 := tokenID(parts[2])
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
