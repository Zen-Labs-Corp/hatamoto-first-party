package main

import (
	"strings"
	"testing"
)

func TestSettingsImportDefaults(t *testing.T) {
	for mode, want := range map[string]string{"": "dry", "dry": "dry", "off": "off", "other": "dry"} {
		if got := (settings{ReconcileMode: mode}).reconcileMode(); got != want {
			t.Errorf("mode %q -> %q, want %q", mode, got, want)
		}
	}
	for slug, want := range map[string]string{"pro": "pro", "a-b": "a-b", "Pro!": "", "-x": "", "": "", strings.Repeat("a", 41): ""} {
		if got := (settings{ImportDefaultTier: slug}).defaultTier(); got != want {
			t.Errorf("tier %q -> %q, want %q", slug, got, want)
		}
	}
}
