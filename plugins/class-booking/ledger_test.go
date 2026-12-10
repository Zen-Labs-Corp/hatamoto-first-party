package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestLedgerAppendOnly (ISC-A-4): no SQL of the plugin changes or removes a
// row of the credits ledger; corrections are new rows.
func TestLedgerAppendOnly(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources: %v", err)
	}
	bad := regexp.MustCompile(`(?i)(update\s+cb_credits|delete\s+from\s+cb_credits|truncate\s+(table\s+)?cb_credits)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := bad.FindString(string(raw)); m != "" {
			t.Errorf("%s: %q", f, m)
		}
	}
}
