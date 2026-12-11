package main

import "crypto/rand"

// refAlphabet has no 0, 1, I, L or O: references are read aloud and typed.
const refAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// newBookingRef is "SB-" and six random characters of refAlphabet, drawn
// without modulo bias. It is nine characters, inside the 8 to 16 of the
// sbk_bookings check.
func newBookingRef() (string, error) {
	const limit = 256 - 256%len(refAlphabet) // reject above: every letter equally likely
	out := make([]byte, 0, 6)
	var buf [16]byte
	for len(out) < 6 {
		if _, err := rand.Read(buf[:]); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) < limit && len(out) < 6 {
				out = append(out, refAlphabet[int(b)%len(refAlphabet)])
			}
		}
	}
	return "SB-" + string(out), nil
}
