package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
)

// metaInstall is the tb_meta key of the install id.
const metaInstall = "install"

// installRe is the shape of an install id: 128 bits as lower-case hex.
var installRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// installCache holds the install id for the life of the instance; tests clear
// it.
var installCache string

// installID is a random id of this install, made once and kept in the
// plugin's own tb_meta. Stripe sends every event of an account to every
// endpoint on it, and ids like booking 7 repeat on every site, so each
// idempotency key and each metadata block carries this id, and the webhook
// ignores what carries another one.
func installID() (string, error) {
	if installCache != "" {
		return installCache, nil
	}
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	// As hmacKey: a competing first insert may not be visible to the first read.
	for try := 0; try < 2; try++ {
		var value string
		if err := dbJSON(hmacKeySQL, &value, metaInstall, hex.EncodeToString(buf[:])); err != nil {
			return "", err
		}
		if installRe.MatchString(value) {
			installCache = value
			return value, nil
		}
	}
	return "", errors.New("unusable install id")
}
