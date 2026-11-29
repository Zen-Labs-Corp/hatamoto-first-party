package main

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
)

// bookingCodeAlphabet has no 0, 1, I, L or O: codes are read aloud and typed.
// (codeAlphabet is the hold code alphabet.)
const bookingCodeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// codePrefix is the two-letter start of a booking code: the initials of the
// first two words of the hotel name, a one-word name gives its first two
// letters, anything else BK. Only ASCII letters count.
func codePrefix(hotelName string) string {
	var words []string
	for _, w := range strings.Fields(hotelName) {
		var b []byte
		for i := 0; i < len(w); i++ {
			if c := w[i]; c >= 'a' && c <= 'z' {
				b = append(b, c-32)
			} else if c >= 'A' && c <= 'Z' {
				b = append(b, c)
			}
		}
		if len(b) > 0 {
			words = append(words, string(b))
		}
	}
	switch {
	case len(words) >= 2:
		return words[0][:1] + words[1][:1]
	case len(words) == 1 && len(words[0]) >= 2:
		return words[0][:2]
	}
	return "BK"
}

// newBookingCode is prefix, a dash and four random characters of
// bookingCodeAlphabet, drawn without modulo bias.
func newBookingCode(prefix string) (string, error) {
	const limit = 256 - 256%len(bookingCodeAlphabet) // reject above: every letter equally likely
	out := make([]byte, 0, 4)
	var buf [16]byte
	for len(out) < 4 {
		if _, err := rand.Read(buf[:]); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) < limit && len(out) < 4 {
				out = append(out, bookingCodeAlphabet[int(b)%len(bookingCodeAlphabet)])
			}
		}
	}
	return prefix + "-" + string(out), nil
}

// newPayCode is the Stripe client_reference_id of a booking: "sb" and 24 hex.
func newPayCode() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "sb" + hex.EncodeToString(b[:]), nil
}
