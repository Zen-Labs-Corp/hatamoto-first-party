package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	metaHmacKey = "hmac"
	tokenMinAge = 3 * time.Second
	tokenMaxAge = time.Hour
)

// tokenRe is the shape of a manage secret and of a calendar token: 128 bits
// as lower-case hex.
var tokenRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// keyCache holds the signing key for the life of the instance; tests clear it.
var keyCache []byte

// hmacKeySQL inserts the key when absent and returns the stored one, in one
// statement: two first requests at once both insert, one wins, both read the
// winner.
const hmacKeySQL = `WITH i AS (INSERT INTO tb_meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING RETURNING value)
SELECT to_jsonb(COALESCE((SELECT value FROM i), (SELECT value FROM tb_meta WHERE key = $1)))`

// hmacKey is the signing key of manage links, calendar links and form
// tokens. It lives in the plugin's own table, so hashing protects exports and
// leaked rows, not a copy of the whole database.
func hmacKey() ([]byte, error) {
	if keyCache != nil {
		return keyCache, nil
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return nil, err
	}
	// The statement's snapshot may predate a competing first insert (the
	// insert then does nothing and the read sees nothing): ask once more.
	var key []byte
	for try := 0; try < 2 && key == nil; try++ {
		var value string
		if err := dbJSON(hmacKeySQL, &value, metaHmacKey, hex.EncodeToString(buf[:])); err != nil {
			return nil, err
		}
		if k, err := hex.DecodeString(value); err == nil && len(k) == len(buf) {
			key = k
		}
	}
	if key == nil {
		return nil, errors.New("unusable signing key")
	}
	keyCache = key
	return key, nil
}

// newSecret is a 128-bit random secret as 32 lower-case hex characters.
func newSecret() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func mac(key []byte, domain, msg string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(domain + ":" + msg))
	return hex.EncodeToString(m.Sum(nil))
}

// icsToken is the calendar token of a manage secret: it opens the calendar
// file and nothing else, and does not reveal the secret.
func icsToken(key []byte, secret string) string {
	return mac(key, "ics-token", secret)[:32]
}

// atRest is what the database keeps of a token: kind ("manage" or "ics")
// keeps the hash of one kind from matching a token of the other.
func atRest(key []byte, kind, tok string) string {
	return mac(key, kind, tok)
}

// formToken is the time token a form carries: issue time in milliseconds, a
// dot and its signature.
func formToken(key []byte) string {
	issued := strconv.FormatInt(now().UnixMilli(), 10)
	return issued + "." + mac(key, "form", issued)
}

// tokenFresh reports whether token was issued by this plugin between three
// seconds and an hour ago.
func tokenFresh(key []byte, token string) bool {
	issued, sig, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(sig)
	want, _ := hex.DecodeString(mac(key, "form", issued))
	if err != nil || !hmac.Equal(got, want) {
		return false
	}
	ms, err := strconv.ParseInt(issued, 10, 64)
	if err != nil {
		return false
	}
	age := now().Sub(time.UnixMilli(ms))
	return age >= tokenMinAge && age <= tokenMaxAge
}

// consumeTokenSQL ($1 key, $2 lifetime in seconds) records a form token as
// used and tells whether this call was the first to use it.
const consumeTokenSQL = `WITH used AS (INSERT INTO tb_meta (key, value, expires_at) VALUES ($1, '1', now() + make_interval(secs => $2::int))
  ON CONFLICT (key) DO NOTHING RETURNING 1)
SELECT to_jsonb(EXISTS (SELECT 1 FROM used))`

// consumeFormToken makes a token that tokenFresh accepted single-use: true
// for the first call with a token, false for any later one. The rows are
// removed by the maintain cron once the token could no longer pass
// tokenFresh.
func consumeFormToken(token string) (bool, error) {
	_, sig, ok := strings.Cut(token, ".")
	if !ok {
		return false, nil
	}
	var first bool
	err := dbJSON(consumeTokenSQL, &first, "ft:"+sig, int(tokenMaxAge.Seconds()))
	return first, err
}
