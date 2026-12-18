package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every section that styles .tb-btn must give anchor buttons their own
// foreground and background, so a theme's link colour (often light, on a
// transparent button) cannot drop the label below 4.5:1.
func TestAnchorButtonsOwnColours(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections: %v", err)
	}
	anchor := regexp.MustCompile(`a\.tb-btn,a\.tb-btn:visited,a\.tb-btn:hover\{color:#fff;background:#2b2118;border-color:#2b2118\}`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if !strings.Contains(s, ".tb-btn{") && !strings.Contains(s, ".tb-btn,") {
			continue
		}
		if !anchor.MatchString(s) {
			t.Errorf("%s styles .tb-btn without the anchor button colours", f)
		}
		for _, line := range strings.Split(s, "\n") {
			if strings.Contains(line, ".tb-btn") && !strings.Contains(line, "a.tb-btn") &&
				regexp.MustCompile(`[{;]color:#(fff|ffffff|fff8f0)`).MatchString(line) {
				t.Errorf("%s: light foreground without its own background: %s", f, line)
			}
		}
	}
}
