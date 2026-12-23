package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// giftAlphabet is Crockford base32 (CONTRACT.md section 24): 0-9 and A-Z
// without I, L, O and U.
const giftAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// giftCodeLen is the number of symbols of a code: 16 x 5 bits = 80 bits.
const giftCodeLen = 16

// maxGiftInput caps what a lookup reads before normalising; the form field is
// maxlength 64.
const maxGiftInput = 64

// newGiftCode returns a code of 16 symbols from the host random source.
func newGiftCode() (string, error) {
	b := make([]byte, giftCodeLen*5/8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return giftCodeFromBytes(b), nil
}

// giftCodeFromBytes reads 10 bytes as 16 groups of 5 bits, high bits first.
func giftCodeFromBytes(b []byte) string {
	out := make([]byte, 0, giftCodeLen)
	var acc uint
	bits := 0
	for _, x := range b {
		acc = acc<<8 | uint(x)
		bits += 8
		for bits >= 5 {
			bits -= 5
			out = append(out, giftAlphabet[acc>>uint(bits)&31])
		}
		acc &= 1<<uint(bits) - 1
	}
	return string(out)
}

// normaliseGiftCode trims, upper-cases and drops spaces and dashes; it never
// maps look-alike characters. It is ok only for exactly 16 alphabet symbols.
func normaliseGiftCode(s string) (string, bool) {
	if len(s) > maxGiftInput {
		return "", false
	}
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(s)))
	if len(s) != giftCodeLen {
		return "", false
	}
	for i := range len(s) {
		if strings.IndexByte(giftAlphabet, s[i]) < 0 {
			return "", false
		}
	}
	return s, true
}

// giftHash is the hex sha-256 of a normalised code, the only form stored.
func giftHash(code string) string {
	h := sha256.Sum256([]byte(code))
	return hex.EncodeToString(h[:])
}

// giftLast4 is the last four symbols of a normalised code.
func giftLast4(code string) string { return code[len(code)-4:] }

// giftGroups shows a normalised code as XXXX-XXXX-XXXX-XXXX.
func giftGroups(code string) string {
	return code[0:4] + "-" + code[4:8] + "-" + code[8:12] + "-" + code[12:16]
}
