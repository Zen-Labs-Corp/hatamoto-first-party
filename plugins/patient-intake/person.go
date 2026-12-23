package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// keyOf returns the hex HMAC-SHA256 of norm under the person key. An empty
// value returns "" without a host call. Neither the value nor the key is
// ever logged.
func keyOf(norm string) (string, error) {
	if norm == "" {
		return "", nil
	}
	key, err := personKey()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(norm))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// emailKey is the matching key of an email address: the lower-cased, trimmed
// address under the person key (CONTRACT section 10).
func emailKey(email string) (string, error) {
	return keyOf(strings.ToLower(strings.TrimSpace(email)))
}

// birthKey is the matching key of a YYYY-MM-DD birth date. The plain date is
// never stored, only this key.
func birthKey(date string) (string, error) {
	return keyOf(strings.TrimSpace(date))
}

// personFromAnswers picks what the person row keeps from one step: the first
// email field, and the field keyed birth_date of type date (D11, D12).
func personFromAnswers(st formStep, a answers) (email, birth string) {
	for _, f := range st.Fields {
		v := a[f.Key]
		if len(v) == 0 {
			continue
		}
		switch {
		case f.Type == typeEmail && email == "":
			email = v[0]
		case f.Type == typeDate && f.Key == birthKeyField && birth == "":
			birth = v[0]
		}
	}
	return email, birth
}
