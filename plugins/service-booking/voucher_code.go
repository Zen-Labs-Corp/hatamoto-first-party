package main

import (
	"crypto/rand"
	"strings"
)

// crockford is Crockford base32: no I, L, O or U. Eight characters of five
// bits are a 40-bit code.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// newVoucherCode is "XXXX-XXXX" from crypto/rand, with "PFX-" in front when
// the prefix is set. 32 divides 256, so no draw is rejected.
func newVoucherCode(prefix string) (string, error) {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	bits := uint64(b[0])<<32 | uint64(b[1])<<24 | uint64(b[2])<<16 | uint64(b[3])<<8 | uint64(b[4])
	body := make([]byte, 8)
	for i := range body {
		body[i] = crockford[(bits>>(35-5*uint(i)))&31]
	}
	return formatVoucherCode(prefix, string(body)), nil
}

func formatVoucherCode(prefix, body string) string {
	out := body[:4] + "-" + body[4:]
	if prefix != "" {
		out = prefix + "-" + out
	}
	return out
}

// normalizeVoucherCode turns what a person typed into the stored form: case,
// spaces and dashes do not matter and O, I and L read as 0, 1 and 1 inside
// the eight-character body. The letters before the body are the prefix (up to
// four capitals, kept as typed apart from case). ok is false for anything
// that cannot be a code.
func normalizeVoucherCode(in string) (string, bool) {
	var clean []byte
	for i := 0; i < len(in); i++ {
		switch c := in[i]; {
		case c == ' ' || c == '-':
		case c >= 'a' && c <= 'z':
			clean = append(clean, c-'a'+'A')
		case c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			clean = append(clean, c)
		default:
			return "", false
		}
	}
	if len(clean) < 8 || len(clean) > 12 {
		return "", false
	}
	prefix, body := string(clean[:len(clean)-8]), clean[len(clean)-8:]
	if !voucherPrefixRe.MatchString(prefix) {
		return "", false
	}
	for i, c := range body {
		switch c {
		case 'O':
			body[i] = '0'
		case 'I', 'L':
			body[i] = '1'
		}
		if !strings.ContainsRune(crockford, rune(body[i])) {
			return "", false
		}
	}
	return formatVoucherCode(prefix, string(body)), true
}

// normalizeTypedCode is normalizeVoucherCode for a code typed against the
// site's prefix: eight characters typed without it get the prefix put in front.
func normalizeTypedCode(in, prefix string) (string, bool) {
	code, ok := normalizeVoucherCode(in)
	if ok && prefix != "" && len(code) == len("XXXX-XXXX") {
		code = prefix + "-" + code
	}
	return code, ok
}
