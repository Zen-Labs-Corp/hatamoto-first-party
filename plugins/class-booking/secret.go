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
	"sync"
	"time"
)

const (
	metaKey     = "hmac"
	tokenMaxAge = 2 * time.Hour
)

var (
	keyMu    sync.Mutex
	keyCache []byte
)

// signingKey is the key of the form time tokens, csrf values and .ics links.
// It is generated on first use: two first requests at once both insert, one
// wins, both read the winner. It is kept in memory after the first success.
func signingKey() ([]byte, error) {
	keyMu.Lock()
	defer keyMu.Unlock()
	if keyCache != nil {
		return keyCache, nil
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return nil, err
	}
	if err := dbExec(`INSERT INTO cb_meta (key, value) VALUES ($1::text, $2::text) ON CONFLICT ON CONSTRAINT cb_meta_pkey DO NOTHING`,
		metaKey, hex.EncodeToString(buf[:])); err != nil {
		return nil, err
	}
	var value string
	if err := dbJSON(`SELECT to_jsonb(value) FROM cb_meta WHERE key = $1::text`, &value, metaKey); err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != len(buf) {
		return nil, errors.New("unusable signing key")
	}
	keyCache = key
	return key, nil
}

func mac(key []byte, msg string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

// formToken is the time token a form carries: issue time in milliseconds, a
// dot and its signature.
func formToken(key []byte) string {
	issued := strconv.FormatInt(now().UnixMilli(), 10)
	return issued + "." + mac(key, issued)
}

// tokenFresh reports whether token was issued by this plugin between minAge
// and two hours ago.
func tokenFresh(key []byte, token string, minAge time.Duration) bool {
	issued, sig, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(mac(key, issued))) {
		return false
	}
	ms, err := strconv.ParseInt(issued, 10, 64)
	if err != nil {
		return false
	}
	age := now().Sub(time.UnixMilli(ms))
	return age >= minAge && age <= tokenMaxAge
}

// csrfFor is the form value of a signed-in post: it belongs to one session, is
// never stored and never leaves the page of that session.
func csrfFor(key []byte, tokenHash string) string {
	return mac(key, "csrf:"+tokenHash)[:32]
}

var idTokenRe = regexp.MustCompile(`^[0-9]{1,16}\.[0-9a-f]{32}$`)

// signID turns a row id into the token put in links: the id, a dot and its
// signature. kind keeps a token of one kind from passing as another.
func signID(key []byte, kind string, id int64) string {
	n := strconv.FormatInt(id, 10)
	return n + "." + mac(key, kind+":"+n)[:32]
}

// verifyID returns the id of a token signID made, and false for any other
// string.
func verifyID(key []byte, kind, tok string) (int64, bool) {
	if !idTokenRe.MatchString(tok) {
		return 0, false
	}
	n, sig, _ := strings.Cut(tok, ".")
	if !hmac.Equal([]byte(sig), []byte(mac(key, kind+":"+n)[:32])) {
		return 0, false
	}
	id, err := strconv.ParseInt(n, 10, 64)
	return id, err == nil && id > 0
}
