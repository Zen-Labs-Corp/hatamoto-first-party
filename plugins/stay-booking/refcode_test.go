package main

import (
	"regexp"
	"testing"
)

func TestCodePrefix(t *testing.T) {
	for in, want := range map[string]string{
		"Casa Albero":        "CA",
		"Hotel":              "HO",
		"":                   "BK",
		"日本":                 "BK",
		"  hotel  du lac  ":  "HD",
		"X":                  "BK",
		"Villa 12 Rosa":      "VR",
		"Café Bar":           "CB",
		"日本 Hotel":           "HO",
		"Grand Hotel Europa": "GH",
	} {
		if got := codePrefix(in); got != want {
			t.Errorf("codePrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

var bookingCodeRe = regexp.MustCompile(`^[A-Z]{2}-[2-9A-HJKMNP-Z]{4}$`)

func TestBookingCodeShape(t *testing.T) {
	seen := map[string]bool{}
	for range 500 {
		c, err := newBookingCode("CA")
		if err != nil || !bookingCodeRe.MatchString(c) {
			t.Fatalf("code %q %v", c, err)
		}
		seen[c] = true
	}
	if len(seen) < 450 {
		t.Errorf("only %d distinct codes in 500", len(seen))
	}
}

func TestPayCodeShape(t *testing.T) {
	c, err := newPayCode()
	if err != nil || !regexp.MustCompile(`^sb[0-9a-f]{24}$`).MatchString(c) {
		t.Errorf("pay code %q %v", c, err)
	}
}
