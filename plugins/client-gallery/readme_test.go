package main

import (
	"os"
	"strings"
	"testing"
)

// readme returns README.md as text.
func readme(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestReadmeSections checks that the README keeps its fixed sections.
func TestReadmeSections(t *testing.T) {
	s := readme(t)
	for _, h := range []string{"## Use", "## Settings", "## Permissions", "## Data kept", "## Limits", "## Build", "## License"} {
		if !strings.Contains(s, h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
}

// TestReadmeDataKept checks that Data kept names every table and the key retention facts.
func TestReadmeDataKept(t *testing.T) {
	s := readme(t)
	i := strings.Index(s, "## Data kept")
	if i < 0 {
		t.Fatal("no Data kept section")
	}
	sec := s[i+len("## Data kept"):]
	if j := strings.Index(sec, "\n## "); j >= 0 {
		sec = sec[:j]
	}
	for _, tbl := range contractTables {
		if !strings.Contains(sec, tbl) {
			t.Errorf("Data kept does not name %s", tbl)
		}
	}
	for _, w := range []string{"| Field |", "| Why |", "| Kept |", "client email", "password", "PIN", "token hash", "recipient hash", "90 days", "24 hours", "retention"} {
		if !strings.Contains(sec, w) {
			t.Errorf("Data kept does not mention %q", w)
		}
	}
}
