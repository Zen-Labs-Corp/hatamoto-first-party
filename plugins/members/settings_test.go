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

func TestSettingsOrderYears(t *testing.T) {
	for in, want := range map[int]int{-1: 10, 0: 10, 1: 1, 3: 3, 12: 12, 13: 12, 99: 12} {
		if got := (settings{OrderRetentionYears: in}).orderYears(); got != want {
			t.Errorf("order_retention_years %d -> %d, want %d", in, got, want)
		}
	}
}
