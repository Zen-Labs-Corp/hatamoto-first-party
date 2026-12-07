package main

import (
	"os"
	"strings"
	"testing"
)

// The README states what is kept, why and for how long, and gives a reason
// for each permission.
func TestReadmeDataAndPermissions(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	for _, want := range []string{"1000", "improve", "180 days", "no IP address", "no cookie"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README lacks %q", want)
		}
	}
	for _, perm := range []string{"entities.read", "db", "kv", "settings", "log"} {
		found := false
		for _, line := range strings.Split(readme, "\n") {
			if strings.HasPrefix(line, "| `"+perm+"`") && len(line) > len("| `"+perm+"` | ")+20 {
				found = true
			}
		}
		if !found {
			t.Errorf("README gives no reason for permission %q", perm)
		}
	}
}
