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
	metaHmacKey     = "hmac"
	formTokenMinAge = 3 * time.Second
	formTokenMaxAge = 24 * time.Hour
)

// keyCache holds the signing key for the life of the instance; tests clear it.
var keyCache []byte

// editTokenRe is the shape of an edit token: 256 bits as lower-case hex.
var editTokenRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// hmacKeySQL inserts the key when absent and returns the stored one, in one
// statement: two first requests at once both insert, one wins, both read the
// winner.
const hmacKeySQL = `WITH i AS (INSERT INTO meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING RETURNING value)
SELECT to_jsonb(COALESCE((SELECT value FROM i), (SELECT value FROM meta WHERE key = $1)))`

// hmacKey is the signing key of form tokens. It lives in the plugin's own table.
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

func mac(key []byte, domain, msg string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(domain + ":" + msg))
	return hex.EncodeToString(m.Sum(nil))
}

// formToken is the time token a form carries: issue time in milliseconds, a
// random nonce and the signature of both, joined by dots. The nonce keeps two
// pages opened in the same millisecond from sharing a token (the second post
// would be told the form had expired).
func formToken(key []byte) string {
	issued := strconv.FormatInt(clock().UnixMilli(), 10)
	var b [8]byte
	_, _ = rand.Read(b[:])
	nonce := hex.EncodeToString(b[:])
	return issued + "." + nonce + "." + mac(key, "form", issued+"."+nonce)
}

// formTokenCheck reports whether token carries this plugin's signature and,
// when it does, how old it is. Tokens of the earlier two-part form (issue time
// and signature) still count, so forms open during an update keep working.
func formTokenCheck(key []byte, token string) (signed bool, age time.Duration) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 && len(parts) != 3 {
		return false, 0
	}
	issued, sig := parts[0], parts[len(parts)-1]
	signedText := issued
	if len(parts) == 3 {
		signedText = issued + "." + parts[1]
	}
	got, err := hex.DecodeString(sig)
	want, _ := hex.DecodeString(mac(key, "form", signedText))
	if err != nil || !hmac.Equal(got, want) {
		return false, 0
	}
	ms, err := strconv.ParseInt(issued, 10, 64)
	if err != nil {
		return false, 0
	}
	return true, clock().Sub(time.UnixMilli(ms))
}

// tokenFresh reports whether token was issued by this plugin between three
// seconds and 24 hours ago.
func tokenFresh(key []byte, token string) bool {
	signed, age := formTokenCheck(key, token)
	return signed && age >= formTokenMinAge && age <= formTokenMaxAge
}

// consumeTokenSQL ($1 key, $2 now, $3 lifetime in seconds) records a form
// token as used and tells whether this call was the first to use it.
const consumeTokenSQL = `WITH used AS (INSERT INTO meta (key, value, expires_at) VALUES ($1, '1', $2::timestamptz + make_interval(secs => $3::int))
  ON CONFLICT (key) DO NOTHING RETURNING 1)
SELECT to_jsonb(EXISTS (SELECT 1 FROM used))`

// consumeFormToken makes a token that tokenFresh accepted single-use: true
// for the first call with a token, false for any later one. The tidy cron
// removes the rows once they expire.
func consumeFormToken(token string) (bool, error) {
	_, sig, ok := strings.Cut(token, ".")
	if !ok {
		return false, nil
	}
	var first bool
	err := dbJSON(consumeTokenSQL, &first, "ft:"+sig, clock().UTC().Format(time.RFC3339), int(formTokenMaxAge.Seconds()))
	return first, err
}

// usedTokenSQL ($1 key) tells whether a form token has been used up.
const usedTokenSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM meta WHERE key = $1))`

// formTokenUsed reports whether a post already used up the token.
func formTokenUsed(token string) (bool, error) {
	_, sig, ok := strings.Cut(token, ".")
	if !ok {
		return false, nil
	}
	var used bool
	err := dbJSON(usedTokenSQL, &used, "ft:"+sig)
	return used, err
}

// releaseFormToken gives a consumed token back after the post it was spent on
// stored nothing, so the speaker can send again with the same form.
func releaseFormToken(token string) {
	if _, sig, ok := strings.Cut(token, "."); ok {
		_ = dbExec(`DELETE FROM meta WHERE key = $1`, "ft:"+sig)
	}
}

// newEditToken is a 256-bit random edit token as 64 lower-case hex characters.
func newEditToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// tokenHashHex is the hex SHA-256 of a token: all the database keeps of it
// (SQL turns it into bytea with decode($n, 'hex')).
func tokenHashHex(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}
