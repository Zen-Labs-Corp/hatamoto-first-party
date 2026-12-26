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

var tokenRe = regexp.MustCompile(`^[0-9a-f]{32}\.[0-9a-f]{32}$`)

// hmacSecretSQL inserts the candidate key when none exists and answers the
// stored key, in one statement. A first request that loses the insert race to
// a concurrent one may not see the winner's row yet and gets null.
const hmacSecretSQL = `WITH ins AS (INSERT INTO stay_meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING RETURNING value)
SELECT to_jsonb(COALESCE((SELECT value FROM ins), (SELECT value FROM stay_meta WHERE key = $1)))`

// hmacSecret is the signing key of booking links and of the form time token.
// It is generated on first use: two first requests at once both insert, one
// wins, both read the winner.
func hmacSecret() ([]byte, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return nil, err
	}
	var value string
	if err := dbJSON(hmacSecretSQL, &value, metaHmacKey, hex.EncodeToString(buf[:])); err != nil {
		return nil, err
	}
	if value == "" {
		if err := dbJSON(`SELECT to_jsonb(value) FROM stay_meta WHERE key = $1`, &value, metaHmacKey); err != nil {
			return nil, err
		}
	}
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != len(buf) {
		return nil, errors.New("unusable signing key")
	}
	return key, nil
}

// tokenMAC signs the issue time of a form token.
func tokenMAC(key []byte, issued string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(issued))
	return hex.EncodeToString(m.Sum(nil))
}

// formNonce is the random part of a form token, 16 lowercase hex characters;
// a variable so the golden test can pin it.
var formNonce = func() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

var nonceRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

// formToken is the time token a form carries: issue time in milliseconds, a
// random nonce, and the signature of both, separated by dots. The nonce keeps
// two tokens issued in the same millisecond apart.
func formToken(key []byte) string {
	head := strconv.FormatInt(now().UnixMilli(), 10) + "." + formNonce()
	return head + "." + tokenMAC(key, head)
}

// splitFormToken cuts a token into what the signature covers (head), the issue
// time (issued) and the signature (mac). Two shapes are known: the current
// "<ms>.<nonce>.<mac>" and the "<ms>.<mac>" of tokens issued before the nonce.
func splitFormToken(token string) (head, issued, mac string, ok bool) {
	i := strings.LastIndex(token, ".")
	if i < 0 {
		return "", "", "", false
	}
	head, mac = token[:i], token[i+1:]
	issued, nonce, hasNonce := strings.Cut(head, ".")
	if hasNonce && !nonceRe.MatchString(nonce) {
		return "", "", "", false
	}
	return head, issued, mac, true
}

// tokenFresh reports whether token was issued by this plugin between three
// seconds and an hour ago.
func tokenFresh(key []byte, token string) bool {
	head, issued, mac, ok := splitFormToken(token)
	if !ok {
		return false
	}
	got, err := hex.DecodeString(mac)
	want, _ := hex.DecodeString(tokenMAC(key, head))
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

// newCode is a 128-bit random code as 32 lowercase hex characters.
func newCode() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func codeMAC(key []byte, kind, code string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(kind + ":" + code))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// signCode turns a code into the token put in links: code, a dot and its
// signature. kind (booking, ics) keeps a token of one kind from passing as
// another.
func signCode(key []byte, kind, code string) string {
	return code + "." + codeMAC(key, kind, code)
}

// verifyToken returns the code of a token signCode made, and false for any
// other string.
func verifyToken(key []byte, kind, tok string) (string, bool) {
	if !tokenRe.MatchString(tok) {
		return "", false
	}
	code, mac, _ := strings.Cut(tok, ".")
	if !hmac.Equal([]byte(mac), []byte(codeMAC(key, kind, code))) {
		return "", false
	}
	return code, true
}
