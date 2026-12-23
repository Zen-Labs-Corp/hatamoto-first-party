package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// allowedPhoto lists the fixed names that may contain the word: the page query
// key, the entity schema fixtures and the CSS prefix.
var allowedPhoto = strings.NewReplacer("client_gallery_photo", "", "cg-photo", "", `"photo"`, "", "?photo=", "")

var photoWord = regexp.MustCompile(`(?i)photo`)

// neutralFiles lists the files the neutrality test scans.
func neutralFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pat := range []string{"*.go", "migrations/*.sql", "plugin.json", "ui/*", "sections/*", "assets/*", "*_test.js"} {
		m, err := filepath.Glob(pat)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	return files
}

// TestNeutralWords checks that "photo" appears only in its fixed names and that
// the public text never uses the planning word.
func TestNeutralWords(t *testing.T) {
	files := neutralFiles(t)
	if len(files) < 10 {
		t.Fatalf("only %d files scanned", len(files))
	}
	for _, f := range files {
		if f == "neutral_test.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if photoWord.MatchString(allowedPhoto.Replace(string(b))) {
			t.Errorf("%s uses the word photo outside its fixed names", f)
		}
	}
	for _, f := range append(neutralFiles(t), "README.md") {
		if f == "neutral_test.go" || strings.HasSuffix(f, ".go") || strings.HasSuffix(f, ".sql") || f == "plugin.json" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(b)), "br"+"ief") {
			t.Errorf("%s uses a planning word in public text", f)
		}
	}
}
