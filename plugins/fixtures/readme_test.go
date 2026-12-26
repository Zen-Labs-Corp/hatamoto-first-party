package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readme(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// readmeSection is the text under "## name" up to the next "## ".
func readmeSection(t *testing.T, name string) string {
	t.Helper()
	_, after, ok := strings.Cut(readme(t), "\n## "+name+"\n")
	if !ok {
		t.Fatalf("README has no %q section", name)
	}
	section, _, _ := strings.Cut(after, "\n## ")
	return section
}

func TestReadmeSections(t *testing.T) {
	text := readme(t)
	if !strings.HasPrefix(text, "# fixtures\n") {
		t.Error("README does not start with # fixtures")
	}
	last := -1
	for _, h := range []string{"Use", "Settings", "Permissions", "Data kept", "Import CSV", "Generate", "Limits", "Build", "License"} {
		readmeSection(t, h)
		at := strings.Index(text, "\n## "+h+"\n")
		if at < last {
			t.Errorf("README section %q is out of order", h)
		}
		last = at
	}
	use := readmeSection(t, "Use")
	for _, want := range []string{"`match`", "schemas/match.json", "/matches/{slug}", "postponed"} {
		if !strings.Contains(use, want) {
			t.Errorf("README Use does not mention %s", want)
		}
	}
}

func TestReadmeExplainsPermissions(t *testing.T) {
	section := readmeSection(t, "Permissions")
	for _, p := range loadManifest(t).Permissions {
		if !strings.Contains(section, "- `"+string(p)+"`: ") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
	line := regexp.MustCompile("(?m)^- `entities.write.own`.*$").FindString(section)
	if !strings.Contains(line, "match") || !strings.Contains(line, "60") {
		t.Errorf("README does not explain the write limit: %q", line)
	}
}

func TestReadmeNeutral(t *testing.T) {
	text := readme(t)
	for _, bad := range []string{"local" + "host", "/ho" + "me/", ".p" + "i/", "Goland" + "Projects"} {
		if strings.Contains(text, bad) {
			t.Errorf("README contains %q", bad)
		}
	}
}

func TestReadmeDataKept(t *testing.T) {
	section := readmeSection(t, "Data kept")
	for _, want := range []string{"7 days", "manager", "until the owner deletes the season"} {
		if !strings.Contains(section, want) {
			t.Errorf("README Data kept does not say %q", want)
		}
	}
}

func TestReadmeImportColumns(t *testing.T) {
	section := readmeSection(t, "Import CSV")
	for _, col := range append(append([]string{}, sideColumns...), fixtureColumns...) {
		if !strings.Contains(section, "`"+col+"`") {
			t.Errorf("README Import CSV does not name column %s", col)
		}
	}
}
