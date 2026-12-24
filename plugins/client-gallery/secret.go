package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Parameters: about 124 ms per hash in wasm (wazero) with 8 MiB of memory;
// the manifest sets memory_pages 1024 (64 MiB, the host maximum) because at 512
// the 8 MiB block could not always be allocated once the heap had grown on big
// grid pages.
const (
	hashMemKiB  = 8192
	hashTime    = 3
	hashThreads = 1
	hashKeyLen  = 32
	hashSaltLen = 16

	// A larger block cannot fit in the 64 MiB linear memory next to the heap.
	maxVerifyMemKiB = 16384
	maxVerifyTime   = 10
)

// hashSecret returns "$argon2id$v=19$m=8192,t=3,p=1$<salt>$<key>" with the
// salt and key in unpadded standard base64.
func hashSecret(secret string) (string, error) {
	salt := make([]byte, hashSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(secret), salt, hashTime, hashMemKiB, hashThreads, hashKeyLen)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, hashMemKiB, hashTime, hashThreads,
		enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

// checkSecret is verifySecret; tests replace it to count hash runs.
var checkSecret = verifySecret

// verifySecret reports whether secret matches stored. It refuses an unknown
// prefix or version, m above 16384, t above 10, p other than 1 and a salt or
// key of the wrong length, and compares in constant time.
func verifySecret(stored, secret string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false
	}
	var version int
	if n, err := fmt.Sscanf(parts[2], "v=%d", &version); n != 1 || err != nil || version != argon2.Version {
		return false
	}
	var mem, t, p uint32
	if n, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &t, &p); n != 3 || err != nil {
		return false
	}
	if mem < 8 || mem > maxVerifyMemKiB || t < 1 || t > maxVerifyTime || p != 1 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil || len(salt) != hashSaltLen {
		return false
	}
	want, err := enc.DecodeString(parts[5])
	if err != nil || len(want) != hashKeyLen {
		return false
	}
	got := argon2.IDKey([]byte(secret), salt, t, mem, uint8(p), hashKeyLen)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// validPassword reports whether s is 6 to 128 bytes of valid UTF-8 without control characters.
func validPassword(s string) bool {
	if len(s) < 6 || len(s) > 128 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// validPIN reports whether s is exactly four ASCII digits.
func validPIN(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
