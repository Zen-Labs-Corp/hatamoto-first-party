package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestVoucherCodeShape(t *testing.T) {
	plain := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`)
	prefixed := regexp.MustCompile(`^GV-[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`)
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		c, err := newVoucherCode("")
		if err != nil || !plain.MatchString(c) {
			t.Fatalf("code %q, %v", c, err)
		}
		seen[c] = true
		p, err := newVoucherCode("GV")
		if err != nil || !prefixed.MatchString(p) {
			t.Fatalf("prefixed code %q, %v", p, err)
		}
		if back, ok := normalizeVoucherCode(p); !ok || back != p {
			t.Fatalf("normalize(%q) = %q, %v: a printed code must map to itself", p, back, ok)
		}
		if back, ok := normalizeVoucherCode(c); !ok || back != c {
			t.Fatalf("normalize(%q) = %q, %v", c, back, ok)
		}
	}
	if len(seen) < 995 {
		t.Errorf("%d distinct codes in 1000 draws", len(seen))
	}
}

func TestNormalizeVoucherCode(t *testing.T) {
	for _, in := range []string{"gv-9d3f w7ha", "GV-9D3F-W7HA", "GV9D3FW7HA", " gv 9d3f-w7ha "} {
		if got, ok := normalizeVoucherCode(in); !ok || got != "GV-9D3F-W7HA" {
			t.Errorf("normalize(%q) = %q, %v", in, got, ok)
		}
	}
	for in, want := range map[string]string{
		"gv-9d3f-w7hO":  "GV-9D3F-W7H0",
		"gv-9d3f-w7hI":  "GV-9D3F-W7H1",
		"gv-9d3f-w7hl":  "GV-9D3F-W7H1",
		"9d3f-w7ha":     "9D3F-W7HA",
		"GOLD-9D3FW7HA": "GOLD-9D3F-W7HA", // the prefix is not mapped
	} {
		if got, ok := normalizeVoucherCode(in); !ok || got != want {
			t.Errorf("normalize(%q) = %q, %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "9D3F", "GV-9D3F-W7HU", "GV-9D3F-W7H!", "GV-9D3F-W7HA-1", "TOOLONG-9D3F-W7HA", "G1-9D3F-W7HA", "9D3F-W7HA\n"} {
		if got, ok := normalizeVoucherCode(in); ok {
			t.Errorf("normalize(%q) = %q, want refused", in, got)
		}
	}
}

func TestNormalizeTypedCode(t *testing.T) {
	for in, want := range map[string]string{"abcd2345": "GV-ABCD-2345", "abcd-2345": "GV-ABCD-2345", "gv abcd2345": "GV-ABCD-2345"} {
		if exact, got, ok := normalizeTypedCode(in, "GV"); !ok || got != want {
			t.Errorf("normalizeTypedCode(%q) = %q, %v, want %q", in, got, ok, want)
		} else if exact != strings.TrimPrefix(want, "GV-") && in != "gv abcd2345" {
			t.Errorf("normalizeTypedCode(%q) exact = %q", in, exact)
		}
	}
	if exact, got, ok := normalizeTypedCode("abcd2345", ""); !ok || got != "ABCD-2345" || exact != got {
		t.Errorf("no prefix set: %q %q, %v", exact, got, ok)
	}
}
