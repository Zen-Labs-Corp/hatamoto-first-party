package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readmeSection(t *testing.T, name string) string {
	t.Helper()
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## "+name+"\n")
	if !ok {
		t.Fatalf("README has no %q section", name)
	}
	section, _, _ := strings.Cut(after, "\n## ")
	return section
}

func TestReadmeSections(t *testing.T) {
	readme := readFile(t, "README.md")
	if !strings.HasPrefix(readme, "# patient-intake\n\n"+loadManifest(t).Description+"\n") {
		t.Error("README does not start with the plugin name and the manifest description")
	}
	for _, h := range []string{"Use", "Settings", "Permissions", "Data kept", "Limits", "Build", "License"} {
		if !strings.Contains(readme, "\n## "+h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
}

// Every permission is explained in the README.
func TestReadmeExplainsPermissions(t *testing.T) {
	section := readmeSection(t, "Permissions")
	for _, p := range loadManifest(t).Permissions {
		if !strings.Contains(section, "- `"+p+"`") {
			t.Errorf("README Permissions does not explain %s", p)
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

func TestReadmePagePaths(t *testing.T) {
	readme := readFile(t, "README.md")
	paths := loadManifest(t).PagePaths
	if len(paths) != 2 {
		t.Fatalf("%d page paths, want 2", len(paths))
	}
	for _, p := range paths {
		if !strings.Contains(readme, "`"+p+"`") {
			t.Errorf("README does not mention the page path %s", p)
		}
	}
}

func TestReadmeDataKept(t *testing.T) {
	section := readmeSection(t, "Data kept")
	for _, want := range []string{"| Field |", "| Why |", "| Kept |", "Access log", "Answers (sealed per step)"} {
		if !strings.Contains(section, want) {
			t.Errorf("Data kept does not contain %q", want)
		}
	}
}

// TestReadmeStartButton: the README says how to put the form on a page.
func TestReadmeStartButton(t *testing.T) {
	if !strings.Contains(readmeSection(t, "Use"), "`intake_cta`") {
		t.Error("README Use does not mention intake_cta")
	}
}

func TestChangelogVersion(t *testing.T) {
	if want := "## " + loadManifest(t).Version; !strings.Contains(readFile(t, "CHANGELOG.md"), want) {
		t.Errorf("CHANGELOG.md has no %q", want)
	}
}

// The repository is public: no planning or machine-specific text in what ships.
func TestPublicTextNeutral(t *testing.T) {
	banned := []string{".p" + "i/", "Goland" + "Projects", "/ho" + "me/", "brief", "prompt.md"}
	for _, f := range []string{"README.md", "CHANGELOG.md", "ui/index.html", "ui/app.css", "ui/app.js", "ui/readers.js", "ui/inbox.js"} {
		src := strings.ToLower(readFile(t, f))
		for _, b := range banned {
			if strings.Contains(src, strings.ToLower(b)) {
				t.Errorf("%s contains %q", f, b)
			}
		}
	}
}

// TestReadmeNotRequested: the README names what the plugin does not ask for.
func TestReadmeNotRequested(t *testing.T) {
	section := readmeSection(t, "Permissions")
	for _, want := range []string{"Not requested:", "http.fetch", "site.scripts"} {
		if !strings.Contains(section, want) {
			t.Errorf("README Permissions does not mention %q", want)
		}
	}
}

// TestNeutralNames: no vertical word in a Go, SQL or JSON file of the plugin
// except the plugin name and the starter forms.
func TestNeutralNames(t *testing.T) {
	banned := []string{"clin" + "ic", "pati" + "ent", "hea" + "lth", "medi" + "cal", "den" + "tal", "ther" + "ap"}
	name := strings.NewReplacer("patient-intake", "", "patient_intake", "")
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(path)
		if d.IsDir() {
			if slash == "kit-schemas" || slash == "starters" || slash == "build" {
				return filepath.SkipDir
			}
			return nil
		}
		if ext := filepath.Ext(path); ext != ".go" && ext != ".sql" && ext != ".json" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := strings.ToLower(name.Replace(strings.ToLower(string(raw))))
		for _, b := range banned {
			if strings.Contains(src, b) {
				t.Errorf("%s contains a vertical word (%d letters starting %q)", slash, len(b), b[:3])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
