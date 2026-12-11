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
	metaTokenKey = "token_key"
	tokenMinAge  = 3 * time.Second
	tokenMaxAge  = time.Hour
)

var tokenRe = regexp.MustCompile(`^[0-9a-f]{32}\.[0-9a-f]{32}$`)

// hmacSecret is the signing key of links and of the form time token. It is
// generated on first use: two first requests at once both insert, one wins,
// both read the winner.
func hmacSecret() ([]byte, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return nil, err
	}
	if err := dbExec(hmacInsertSQL, metaTokenKey, hex.EncodeToString(buf[:])); err != nil {
		return nil, err
	}
	var value string
	if err := dbJSON(hmacReadSQL, &value, metaTokenKey); err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != len(buf) {
		return nil, errors.New("unusable signing key")
	}
	return key, nil
}

const (
	hmacInsertSQL = `INSERT INTO sbk_meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING`
	hmacReadSQL   = `SELECT to_jsonb(value) FROM sbk_meta WHERE key = $1`
)

// tokenMAC signs the issue time of a form token.
func tokenMAC(key []byte, issued string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(issued))
	return hex.EncodeToString(m.Sum(nil))
}

// formToken is the time token a form carries: issue time in milliseconds, a
// dash and a random part (two page views in one millisecond never share a
// token), a dot and the signature.
func formToken(key []byte) string {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		panic(err) // crypto/rand does not fail on a working system
	}
	issued := strconv.FormatInt(now().UnixMilli(), 10) + "-" + hex.EncodeToString(nonce[:])
	return issued + "." + tokenMAC(key, issued)
}

// tokenFresh reports whether token was issued by this plugin between three
// seconds and an hour ago.
func tokenFresh(key []byte, token string) bool {
	issued, mac, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(mac)
	want, _ := hex.DecodeString(tokenMAC(key, issued))
	if err != nil || !hmac.Equal(got, want) {
		return false
	}
	msText, _, _ := strings.Cut(issued, "-")
	ms, err := strconv.ParseInt(msText, 10, 64)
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

// signCode turns a secret into the token put in links: the secret, a dot and
// its signature.
func signCode(key []byte, kind, code string) string {
	return code + "." + codeMAC(key, kind, code)
}

// verifyToken returns the secret of a token signCode made for kind, and false
// for any other string. It never says why.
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

// hashSecret is the sha256 hex kept in sbk_holds.token_hash.
func hashSecret(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}
