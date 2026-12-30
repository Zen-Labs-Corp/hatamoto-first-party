package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"
)

const (
	maxFilterBytes = 8192
	filterMACLen   = 32
)

// tokenRe is the shape of a mail token and of a view token: 32 random bytes in
// lower case hex.
var tokenRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// newToken makes a token from 32 random bytes.
func newToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// tokenHash is what is stored for a view token: its sha256 in hex.
func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func mac(key []byte, msg string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

// keyedHash is the hex HMAC of v under a domain, so that the hashes of an
// address, a network and an email never collide with each other.
func keyedHash(key []byte, domain, v string) string {
	return mac(key, domain+":"+v)
}

// emailHash is the keyed hash of the lower-cased address, to group the alerts
// of one mailbox without keeping a second copy readable.
func emailHash(key []byte, email string) string {
	return keyedHash(key, "email", strings.ToLower(email))
}

// mailboxHash is emailHash with the "+tag" of the local part dropped, so that
// plus-aliases of one mailbox count as one for the alert limits. An address
// without a tag hashes as before.
func mailboxHash(key []byte, email string) string {
	return keyedHash(key, "email", mailboxForm(email))
}

// mailboxForm is the lower-cased address with the "+tag" of the local part
// dropped; a value without "@" is only lower-cased.
func mailboxForm(email string) string {
	local, domain, ok := strings.Cut(strings.ToLower(email), "@")
	if !ok {
		return strings.ToLower(email)
	}
	if i := strings.IndexByte(local, '+'); i > 0 {
		local = local[:i]
	}
	return local + "@" + domain
}

// signFilters makes the form field of a search: base64url(raw) "." mac. The
// MAC covers the payload text under the "alert:" domain.
func signFilters(key []byte, raw []byte) string { return signUnder("alert:", key, raw) }

// verifyFilters returns the signed bytes of a field made by signFilters. A
// wrong shape, a wrong MAC or a payload over 8 KiB is !ok.
func verifyFilters(key []byte, s string) ([]byte, bool) { return verifyUnder("alert:", key, s) }

// signFeed and verifyFeed are the same scheme under the "feed:" domain, so a
// feed token never passes as an alert sign-up field and the reverse holds too.
func signFeed(key []byte, raw []byte) string { return signUnder("feed:", key, raw) }

func verifyFeed(key []byte, s string) ([]byte, bool) { return verifyUnder("feed:", key, s) }

func signUnder(domain string, key []byte, raw []byte) string {
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + mac(key, domain+payload)[:filterMACLen]
}

func verifyUnder(domain string, key []byte, s string) ([]byte, bool) {
	payload, sum, ok := strings.Cut(s, ".")
	if !ok || len(sum) != filterMACLen || len(payload) > base64.RawURLEncoding.EncodedLen(maxFilterBytes) {
		return nil, false
	}
	if !hmac.Equal([]byte(sum), []byte(mac(key, domain+payload)[:filterMACLen])) {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || len(raw) > maxFilterBytes {
		return nil, false
	}
	return raw, true
}

// maskEmail shows the first character and the domain: "j***@example.com".
func maskEmail(e string) string {
	at := strings.LastIndex(e, "@")
	if at < 1 {
		return "***"
	}
	first := []rune(e[:at])[0]
	return string(first) + "***" + e[at:]
}
