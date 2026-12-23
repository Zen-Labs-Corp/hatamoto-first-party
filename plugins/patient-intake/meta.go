package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
)

const personKeyLen = 32

const readMetaSQL = `SELECT jsonb_build_object('v', (SELECT value FROM pti_meta WHERE key = $1))`

// readMeta returns the stored (sealed) value of a pti_meta key, "" when missing.
func readMeta(key string) (string, error) {
	var res struct {
		V *string `json:"v"`
	}
	if err := dbJSON(readMetaSQL, &res, key); err != nil {
		return "", err
	}
	if res.V == nil {
		return "", nil
	}
	return *res.V, nil
}

// openPersonKey opens and decodes the stored person key.
func openPersonKey(sealed string) ([]byte, error) {
	plain, ok := openValue(personKeyContext, sealed)
	if !ok {
		return nil, errors.New("person key does not open")
	}
	key, err := base64.RawURLEncoding.DecodeString(plain)
	if err != nil || len(key) != personKeyLen {
		return nil, errors.New("person key is malformed")
	}
	return key, nil
}

// personKey returns the key that hashes email and birth date for matching
// people. The first call creates it: 32 random bytes, stored sealed. A race
// between two first calls leaves one row (ON CONFLICT DO NOTHING); both read
// it back and use that one. The key is never logged and never stored unsealed.
func personKey() ([]byte, error) {
	sealed, err := readMeta(metaPersonKey)
	if err != nil {
		return nil, err
	}
	if sealed == "" {
		raw := make([]byte, personKeyLen)
		if _, err := rand.Read(raw); err != nil {
			return nil, errors.New("no randomness")
		}
		sealed, err = sealValue(personKeyContext, base64.RawURLEncoding.EncodeToString(raw))
		if err != nil {
			return nil, err
		}
		if err := dbExec(`INSERT INTO pti_meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING`, metaPersonKey, sealed); err != nil {
			return nil, err
		}
		if sealed, err = readMeta(metaPersonKey); err != nil {
			return nil, err
		}
		if sealed == "" {
			return nil, errors.New("person key was not stored")
		}
	}
	return openPersonKey(sealed)
}

// hasPersonKey reports whether the person key exists, without creating it.
func hasPersonKey() bool {
	sealed, err := readMeta(metaPersonKey)
	return err == nil && sealed != ""
}
