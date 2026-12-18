package main

import "testing"

// An entry at area precision never shows its street or postcode in a mail.

func TestAutoReplyCardHidesStreetOfAreaEntry(t *testing.T) {
	s := defaultSettings()
	attrs := func(precision string) map[string]any {
		return map[string]any{"address_line": "Mill Lane", "town": "Westleigh", "postcode": "KB3 2NX", "location_precision": precision}
	}
	for _, p := range []string{"area", ""} {
		got := cardOf(s, &entryRef{Name: "Mill House", Attributes: attrs(p)}).Address
		if got != "Westleigh" {
			t.Errorf("precision %q: address = %q, want the town only", p, got)
		}
	}
	if got := cardOf(s, &entryRef{Name: "Mill House", Attributes: attrs("exact")}).Address; got != "Mill Lane, Westleigh, KB3 2NX" {
		t.Errorf("exact: address = %q", got)
	}
}
