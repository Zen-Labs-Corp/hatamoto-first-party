package main

import (
	"strings"
	"testing"
)

func TestReadmeSections(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, h := range []string{"Use", "Settings", "Permissions", "Data kept", "Limits", "Build", "License"} {
		if !strings.Contains(readme, "\n## "+h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
}

// readmeSection returns the text of one "## " section.
func readmeSection(t *testing.T, name string) string {
	t.Helper()
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## "+name+"\n")
	if !ok {
		t.Fatalf("README has no %s section", name)
	}
	section, _, _ := strings.Cut(after, "\n## ")
	return section
}

// Every permission is explained in the README.
func TestReadmeExplainsPermissions(t *testing.T) {
	section := readmeSection(t, "Permissions")
	for _, p := range loadManifest(t).Permissions {
		if !strings.Contains(section, "- `"+p+"`: ") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
}

// Every personal field is listed with its retention.
func TestReadmeDataKept(t *testing.T) {
	section := strings.ToLower(readmeSection(t, "Data kept"))
	for _, want := range []string{"name", "email", "phone", "postcode", "address", "message", "notes", "unmapped", "12 months", "6 years", "365", "token", "version", "typed name", "stripe", "follow-up", "opt-out", "review", "queue", "calendar feed"} {
		if !strings.Contains(section, want) {
			t.Errorf("README Data kept does not mention %q", want)
		}
	}
}

func TestReadmeSettings(t *testing.T) {
	section := readmeSection(t, "Settings")
	for k := range loadManifest(t).Settings.Properties {
		if !strings.Contains(section, "`"+k+"`") {
			t.Errorf("README Settings does not mention %s", k)
		}
	}
}
