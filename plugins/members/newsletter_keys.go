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
)

// Token kinds. Each signs with its own domain, so a token made for one use
// never passes for another (an open pixel token cannot unsubscribe anyone).
const (
	kindListUnsub = "nl.lu"
	kindUnsubYes  = "nl.luyes"
	kindOpen      = "nl.open"
)

// kindClick is the kind of the token of link n of an issue.
func kindClick(n int) string { return "nl.click." + strconv.Itoa(n) }

const signingKeyName = "signing-key"

var nlTokRe = regexp.MustCompile(`^[0-9a-f]{32}\.[0-9a-f]{32}$`)

const (
	sqlKeyInsert = `INSERT INTO newsletter_meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING`
	sqlKeySelect = `SELECT to_jsonb(value) FROM newsletter_meta WHERE key = $1`
)

// nlKey is the install's signing key for suppression hashes and email links.
// It is generated on first use; two first requests at once both insert, one
// wins, both read the winner.
func nlKey() ([]byte, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return nil, err
	}
	if err := dbExec(sqlKeyInsert, signingKeyName, hex.EncodeToString(buf[:])); err != nil {
		return nil, err
	}
	var value string
	if err := dbJSON(sqlKeySelect, &value, signingKeyName); err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != len(buf) {
		return nil, errors.New("unusable signing key")
	}
	return key, nil
}

// newCode is a 128-bit random code as 32 lowercase hex characters.
func newCode() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func tokMAC(key []byte, kind, code string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(kind + "\x00" + code))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// signTok turns a code into the token put in links: the code, a dot and its
// signature for kind. Tokens do not expire: an unsubscribe link must keep
// working as long as the send log does.
func signTok(key []byte, kind, code string) string {
	return code + "." + tokMAC(key, kind, code)
}

// verifyTok returns the code of a token signTok made for kind, and false for
// any other string.
func verifyTok(key []byte, kind, tok string) (string, bool) {
	if !nlTokRe.MatchString(tok) {
		return "", false
	}
	code, mac, _ := strings.Cut(tok, ".")
	if !ctEq(mac, tokMAC(key, kind, code)) {
		return "", false
	}
	return code, true
}

// suppressHash is what the suppression list stores for an address: the keyed
// hash of the trimmed, lower-cased address, 64 lowercase hex characters. The
// address itself is never stored.
func suppressHash(key []byte, addr string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("suppress\x00" + strings.ToLower(strings.TrimSpace(addr))))
	return hex.EncodeToString(m.Sum(nil))
}
