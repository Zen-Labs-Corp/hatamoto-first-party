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

func TestReadmePublicSections(t *testing.T) {
	text := readme(t)
	last := -1
	for _, h := range []string{"Public pages", "Sections and partials", "Template functions", "Calendar feeds", "Search data"} {
		section := readmeSection(t, h)
		at := strings.Index(text, "\n## "+h+"\n")
		if at < last {
			t.Errorf("README section %q is out of order", h)
		}
		last = at
		if strings.TrimSpace(section) == "" {
			t.Errorf("README section %q is empty", h)
		}
	}
	for h, wants := range map[string][]string{
		"Public pages":          {"/fixtures", "/results", "/tables", "`team`", "`venue`", "`page`", "W, D or L"},
		"Sections and partials": {"fixtures_list", "results_list", "next_match", "plugin/fixtures/team", "plugin/fixtures/match"},
		"Template functions":    {"next_match", "last_result", "upcoming", "form", "plugin_fixtures_match", "last_meeting"},
		"Calendar feeds":        {"all.ics", "all_feed", "@fixtures.hatamoto", "SEQUENCE", "15 minutes", "404"},
		"Search data":           {"SportsEvent", "postponed"},
	} {
		section := readmeSection(t, h)
		for _, want := range wants {
			if !strings.Contains(section, want) {
				t.Errorf("README %s does not mention %s", h, want)
			}
		}
	}
	if !strings.Contains(readmeSection(t, "Settings"), "`all_feed`") {
		t.Error("README Settings does not list all_feed")
	}
}
