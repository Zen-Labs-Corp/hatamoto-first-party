package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestReadmeSections(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, h := range []string{"Use", "Enquiries", "Search", "Map", "Mail", "Settings", "Permissions", "Data kept", "Index updates", "Inventory", "Limits", "Contract", "Build", "License"} {
		if !strings.Contains(readme, "\n## "+h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
	for _, bad := range []string{"03:00", "nightly", "reply" + "_to"} {
		if strings.Contains(readme, bad) {
			t.Errorf("README mentions %q", bad)
		}
	}
}

// Every permission is explained in the README.
func TestReadmeExplainsPermissions(t *testing.T) {
	m := loadManifest(t)
	if len(m.Permissions) != 9 {
		t.Fatalf("permissions = %v, want 9", m.Permissions)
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

// Data kept names every column of lst_enquiries.
func TestReadmeExplainsEnquiryColumns(t *testing.T) {
	sql, err := os.ReadFile("migrations/003_enquiries.sql")
	if err != nil {
		t.Fatal(err)
	}
	body := regexp.MustCompile(`(?s)CREATE TABLE lst_enquiries \((.*?)\);`).FindStringSubmatch(string(sql))
	if body == nil {
		t.Fatal("no lst_enquiries table in 003_enquiries.sql")
	}
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## Data kept\n")
	if !ok {
		t.Fatal("README has no Data kept section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	cols := 0
	for _, line := range strings.Split(body[1], "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		cols++
		if !strings.Contains(section, "`"+f[0]+"`") {
			t.Errorf("README Data kept does not explain the column %s", f[0])
		}
	}
	if cols != 15 {
		t.Errorf("columns parsed = %d, want 15", cols)
	}
}
