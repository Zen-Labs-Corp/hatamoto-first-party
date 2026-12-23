package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"
)

const (
	linkKeyPrefix = "pik1_"
	linkInfo      = "intake-link v1"
	linkMaxLen    = 2048
	linkPath      = "/p/patient-intake/start?v=1&d="
	linkLife      = 7 * 24 * time.Hour
)

// linkNonce is where the 12 nonce bytes come from; tests replace it.
var linkNonce io.Reader = rand.Reader

// linkData is the plaintext of a form link. The field order is the key order
// of the link format.
type linkData struct {
	F  string `json:"f"`
	B  string `json:"b"`
	At string `json:"at"`
	N  string `json:"n"`
	E  string `json:"e"`
	P  string `json:"p,omitempty"`
	BD string `json:"bd,omitempty"`
	X  int64  `json:"x"`
}

// linkKey decodes a link key: the prefix off, then 32 bytes of base64url.
func linkKey(k string) ([]byte, bool) {
	rest, ok := strings.CutPrefix(k, linkKeyPrefix)
	if !ok {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil || len(raw) != 32 {
		return nil, false
	}
	return raw, true
}

// sealLink encrypts the link data under the key: HKDF-SHA256 for the AES key,
// AES-256-GCM with a fresh nonce, base64url of nonce and ciphertext.
func sealLink(key string, d linkData) (string, error) {
	raw, ok := linkKey(key)
	if !ok {
		return "", errors.New("bad link key")
	}
	aesKey, err := hkdf.Key(sha256.New, raw, nil, linkInfo, 32)
	if err != nil {
		return "", err
	}
	var pt bytes.Buffer
	enc := json.NewEncoder(&pt)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(d); err != nil {
		return "", err
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(linkNonce, nonce); err != nil {
		return "", err
	}
	out := base64.RawURLEncoding.EncodeToString(gcm.Seal(nonce, nonce, bytes.TrimSuffix(pt.Bytes(), []byte("\n")), nil))
	if len(out) > linkMaxLen {
		return "", errors.New("link too long")
	}
	return out, nil
}

// intakeLink is the address of the client's form for a booking, valid for
// seven days after the start. It is "" without a key, form, origin or ref and
// on any error: the link is an extra, never a reason to fail. Nothing here is
// logged or stored.
func intakeLink(origin, key, form, ref string, at time.Time, name, email, staff, birth string) string {
	if key == "" || form == "" || origin == "" || ref == "" || strings.TrimSpace(name) == "" {
		return ""
	}
	at = at.UTC()
	d, err := sealLink(key, linkData{F: form, B: ref, At: at.Format("2006-01-02T15:04:05Z"), N: name, E: email,
		P: staff, BD: birth, X: at.Add(linkLife).Unix()})
	if err != nil {
		return ""
	}
	return origin + linkPath + url.QueryEscape(d)
}
