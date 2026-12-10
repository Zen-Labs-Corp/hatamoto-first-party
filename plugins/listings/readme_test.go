package main

import (
	"strings"
	"testing"
)

func TestReadmeSections(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, h := range []string{"Use", "Settings", "Permissions", "Data kept", "Index updates", "Inventory", "Limits", "Contract", "Build", "License"} {
		if !strings.Contains(readme, "\n## "+h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
	for _, bad := range []string{"03:00", "nightly"} {
		if strings.Contains(readme, bad) {
			t.Errorf("README mentions %q", bad)
		}
	}
}

// Every permission is explained in the README.
func TestReadmeExplainsPermissions(t *testing.T) {
	m := loadManifest(t)
	if len(m.Permissions) != 5 {
		t.Fatalf("permissions = %v, want 5", m.Permissions)
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "## Permissions")
	if !ok {
		t.Fatal("README has no Permissions section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	for _, p := range m.Permissions {
		if !strings.Contains(section, "- `"+p+"`") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
}

// Every setting is in the README table.
func TestReadmeListsSettings(t *testing.T) {
	m := loadManifest(t)
	_, after, ok := strings.Cut(readFile(t, "README.md"), "## Settings")
	if !ok {
		t.Fatal("README has no Settings section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	for key := range m.Settings.Properties {
		if !strings.Contains(section, "| `"+key+"` |") {
			t.Errorf("README Settings does not list %s", key)
		}
	}
}
