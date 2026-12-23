package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strconv"
)

// tokenRe matches a response token: 32 random bytes, base64url, no padding.
var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// stepRe matches the step query value: an index and an optional state suffix.
var stepRe = regexp.MustCompile(`^([1-9][0-9]?)(s|e|big|busy)?$`)

// newToken returns a fresh random response token (43 characters).
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// tokenHash returns the hex sha256 of a token, the value pti_links stores.
func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// stepParam splits a step query value into the 1-based step and its state
// suffix ("" plain, s saved, e errors, big too long, busy start cap).
func stepParam(v string) (n int, state string, ok bool) {
	m := stepRe.FindStringSubmatch(v)
	if m == nil {
		return 0, "", false
	}
	n, _ = strconv.Atoi(m[1])
	return n, m[2], true
}

// stepValue is the inverse of stepParam.
func stepValue(n int, state string) string {
	return strconv.Itoa(n) + state
}
