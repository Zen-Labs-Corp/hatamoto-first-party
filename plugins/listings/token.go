package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"time"
)

const (
	keyHMAC     = "hmac"
	kindICS     = "ics"
	icsLifetime = 30 * 24 * time.Hour
)

// icsTokenRe is the shape of a calendar token: id, expiry (unix seconds) and
// a 32 character MAC, joined by dots.
var icsTokenRe = regexp.MustCompile(`^([1-9][0-9]{0,18})\.([1-9][0-9]{0,11})\.([0-9a-f]{32})$`)

// hmacSecret returns the signing key, making and storing it on first use. kv
// has no insert-if-absent: the key is read back after the write so that two
// simultaneous first calls agree in almost every interleaving. The residual
// race only breaks the link of the losing first confirmation.
func hmacSecret() ([]byte, error) {
	var h string
	found, err := kvGet(keyHMAC, &h)
	if err != nil {
		return nil, err
	}
	if !found {
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, err
		}
		if err := kvSet(keyHMAC, hex.EncodeToString(b[:])); err != nil {
			return nil, err
		}
		if found, err = kvGet(keyHMAC, &h); err != nil {
			return nil, err
		}
		if !found {
			return nil, errors.New("signing key was not stored")
		}
	}
	key, err := hex.DecodeString(h)
	if err != nil || len(key) != 32 {
		return nil, errors.New("signing key is malformed")
	}
	return key, nil
}

func icsMAC(key []byte, id, exp string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(kindICS + ":" + id + "." + exp))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// signICS makes the calendar token of an enquiry: id.expiry.mac.
func signICS(key []byte, id int64, exp time.Time) string {
	i, e := strconv.FormatInt(id, 10), strconv.FormatInt(exp.Unix(), 10)
	return i + "." + e + "." + icsMAC(key, i, e)
}

// verifyICS checks a token. A wrong shape or MAC is !ok; the expiry is read
// only after the MAC is right, and then expired reports a lapsed token.
func verifyICS(key []byte, tok string) (id int64, expired, ok bool) {
	m := icsTokenRe.FindStringSubmatch(tok)
	if m == nil || !hmac.Equal([]byte(m[3]), []byte(icsMAC(key, m[1], m[2]))) {
		return 0, false, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	exp, err2 := strconv.ParseInt(m[2], 10, 64)
	if err != nil || err2 != nil {
		return 0, false, false
	}
	return id, now().After(time.Unix(exp, 0)), true
}
