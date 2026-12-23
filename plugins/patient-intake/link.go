package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Link format constants (CONTRACT appendix "Link format").
const (
	linkKeyPrefix = "pik1_"
	linkInfo      = "intake-link v1"
	maxLinkD      = 2048
	linkNonceLen  = 12
	linkTagLen    = 16
)

// errLinkKey is returned when a link cannot be sealed with the given key.
var errLinkKey = errors.New("link key refused")

var linkRefRe = regexp.MustCompile(`^[A-Z0-9-]{1,40}$`)

// linkPayload is what a booking link says about the booking.
type linkPayload struct {
	Form    string
	Ref     string
	Name    string
	Email   string
	Staff   string
	Birth   string
	At      time.Time
	Expires time.Time
}

// linkResult is the outcome of readLink. It carries no reason on purpose.
type linkResult int

const (
	linkBad linkResult = iota
	linkExpired
	linkOK
)

// linkAESKey decodes a pik1_ key and derives its AES key; ok is false for any
// other shape.
func linkAESKey(key string) ([]byte, bool) {
	rest, found := strings.CutPrefix(key, linkKeyPrefix)
	if !found {
		return nil, false
	}
	ikm, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil || len(ikm) != 32 {
		return nil, false
	}
	aesKey, err := hkdf.Key(sha256.New, ikm, nil, linkInfo, 32)
	if err != nil {
		return nil, false
	}
	return aesKey, true
}

// linkGCM builds the AEAD for a link key.
func linkGCM(key string) (cipher.AEAD, bool) {
	aesKey, ok := linkAESKey(key)
	if !ok {
		return nil, false
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, false
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, false
	}
	return gcm, true
}

// sealLink builds d from a plaintext. A nil nonce means a random one.
func sealLink(key string, plain, nonce []byte) (string, error) {
	gcm, ok := linkGCM(key)
	if !ok {
		return "", errLinkKey
	}
	if nonce == nil {
		nonce = make([]byte, linkNonceLen)
		if _, err := rand.Read(nonce); err != nil {
			return "", err
		}
	}
	if len(nonce) != linkNonceLen {
		return "", errLinkKey
	}
	out := gcm.Seal(append([]byte(nil), nonce...), nonce, plain, nil)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// linkWire is the plaintext JSON; pointers tell a missing key from an empty one.
type linkWire struct {
	F  *string `json:"f"`
	B  *string `json:"b"`
	At *string `json:"at"`
	N  *string `json:"n"`
	E  *string `json:"e"`
	P  *string `json:"p"`
	BD *string `json:"bd"`
	X  *int64  `json:"x"`
}

// readLink opens d with the keys in order (current, previous); slot is the
// index of the key that opened it. at is the time the link is opened. Expiry
// is reported only after the payload opened and parsed, so it says nothing
// about a forged link. Any failure returns the zero payload and linkBad.
func readLink(v, d string, keys []string, at time.Time) (linkPayload, int, linkResult) {
	if v != "1" || d == "" || len(d) > maxLinkD {
		return linkPayload{}, 0, linkBad
	}
	raw, err := base64.RawURLEncoding.DecodeString(d)
	if err != nil || len(raw) < linkNonceLen+linkTagLen {
		return linkPayload{}, 0, linkBad
	}
	for slot, key := range keys {
		gcm, ok := linkGCM(key)
		if !ok {
			continue
		}
		plain, err := gcm.Open(nil, raw[:linkNonceLen], raw[linkNonceLen:], nil)
		if err != nil {
			continue
		}
		p, expiry, ok := parseLink(plain)
		if !ok {
			return linkPayload{}, 0, linkBad
		}
		if at.Unix() > expiry {
			return linkPayload{}, 0, linkExpired
		}
		return p, slot, linkOK
	}
	return linkPayload{}, 0, linkBad
}

// parseLink checks the plaintext of a link field by field.
func parseLink(plain []byte) (linkPayload, int64, bool) {
	var w linkWire
	if json.Unmarshal(plain, &w) != nil {
		return linkPayload{}, 0, false
	}
	if w.F == nil || w.B == nil || w.At == nil || w.N == nil || w.E == nil || w.X == nil {
		return linkPayload{}, 0, false
	}
	name := strings.TrimSpace(*w.N)
	at, err := time.Parse(time.RFC3339, *w.At)
	if err != nil ||
		len(*w.F) > maxSlugLen || !slugRe.MatchString(*w.F) ||
		!linkRefRe.MatchString(*w.B) ||
		name == "" || !plainText(name, 200) ||
		len(*w.E) > 254 || !emailShapeRe.MatchString(*w.E) || !plainText(*w.E, 254) {
		return linkPayload{}, 0, false
	}
	p := linkPayload{Form: *w.F, Ref: *w.B, Name: name, Email: *w.E, At: at, Expires: time.Unix(*w.X, 0).UTC()}
	if w.P != nil {
		if !plainText(*w.P, 120) {
			return linkPayload{}, 0, false
		}
		p.Staff = *w.P
	}
	if w.BD != nil && *w.BD != "" {
		if _, err := time.Parse("2006-01-02", *w.BD); err != nil {
			return linkPayload{}, 0, false
		}
		p.Birth = *w.BD
	}
	return p, *w.X, true
}
