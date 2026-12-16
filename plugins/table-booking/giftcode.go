package main

import (
	"crypto/rand"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Gift card codes are 8 characters of Crockford base32 (40 bits, no I, L, O,
// U) shown as "<prefix>-XXXX-XXXX". The prefix is decoration: it is not part
// of the hash, so a later change of the prefix setting keeps old cards valid.
const (
	crockford      = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	giftCodeLen    = 8
	giftInputRunes = 40
)

// newGiftCode is giftCodeLen random Crockford characters from crypto/rand.
func newGiftCode() (string, error) {
	var b [giftCodeLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	out := make([]byte, giftCodeLen)
	for i, v := range b {
		out[i] = crockford[v%32] // 256 is a multiple of 32: no bias
	}
	return string(out), nil
}

// formatCode is "<prefix>-XXXX-XXXX" for an 8-character body.
func formatCode(prefix, body string) string {
	return prefix + "-" + body[:4] + "-" + body[4:]
}

// normaliseCode turns what a guest typed into the 8-character body, or ""
// when it cannot be one. Case, spaces and dashes are ignored; a leading
// "<letters or digits>-" prefix is dropped when the rest is exactly 8
// characters; O reads as 0, I and L as 1; U and anything outside the alphabet
// refuses.
func normaliseCode(in string) string {
	if utf8.RuneCountInString(in) > giftInputRunes {
		return ""
	}
	in = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in), " ", ""))
	parts := strings.Split(in, "-")
	body := strings.Join(parts, "")
	if len(body) != giftCodeLen && len(parts) > 1 {
		body = strings.Join(parts[1:], "")
		if !alnum(parts[0]) {
			return ""
		}
	}
	if len(body) != giftCodeLen {
		return ""
	}
	out := make([]byte, giftCodeLen)
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch c {
		case 'O':
			c = '0'
		case 'I', 'L':
			c = '1'
		}
		if strings.IndexByte(crockford, c) < 0 {
			return ""
		}
		out[i] = c
	}
	return string(out)
}

// alnum reports whether s is not empty and holds only A-Z and 0-9.
func alnum(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

// codeHash is what the database keeps of a card code (body only).
func codeHash(key []byte, body string) string { return mac(key, "giftcode", body) }

// giftTokenHash is what the database keeps of a card page token.
func giftTokenHash(key []byte, tok string) string { return atRest(key, "gift", tok) }

func giftSealCtx(id int64) string { return "gift:" + strconv.FormatInt(id, 10) }

// sealGiftPair seals the page token and the card code of card id together,
// for the mail and the card page.
func sealGiftPair(id int64, tok, code string) (string, error) {
	return seal(tok+" "+code, giftSealCtx(id))
}

// openGiftPair opens what sealGiftPair sealed; ok is false for any failure.
func openGiftPair(id int64, sealed string) (tok, code string, ok bool) {
	plain, ok := open(sealed, giftSealCtx(id))
	if !ok {
		return "", "", false
	}
	tok, code, ok = strings.Cut(plain, " ")
	if !ok || tok == "" || code == "" {
		return "", "", false
	}
	return tok, code, true
}
