package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func readUI(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("ui/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestEmailsUISafe: the admin page runs under a strict CSP: no inline script or
// style, no HTML from strings, no network, no provider key field.
func TestEmailsUISafe(t *testing.T) {
	banned := []string{
		"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function",
		" style=", `setAttribute("style"`, ".style.", "cssText", "onclick=", "onload=", "onchange=",
		"<style", "javascript:", "fetch(", "XMLHttpRequest",
	}
	for _, name := range []string{"index.html", "app.js", "emails.js", "import.js", "dashboard.js"} {
		src := readUI(t, name)
		for _, b := range banned {
			if strings.Contains(src, b) {
				t.Errorf("ui/%s contains %q", name, b)
			}
		}
	}
	for _, secret := range []string{"postmark_token", "ses_secret", "mailgun_key", "webhook_secret", "type: \"password\""} {
		if strings.Contains(readUI(t, "emails.js"), secret) {
			t.Errorf("ui/emails.js mentions %q", secret)
		}
	}
}

func TestEmailsUIScripts(t *testing.T) {
	var srcs []string
	for _, m := range regexp.MustCompile(`<script[^>]*>`).FindAllString(readUI(t, "index.html"), -1) {
		s := regexp.MustCompile(`src="([^"]*)"`).FindStringSubmatch(m)
		if s == nil {
			t.Fatalf("inline script %q", m)
		}
		srcs = append(srcs, s[1])
	}
	if want := []string{"/plugin-ui/_sdk/bridge.js", "emails.js", "tiers.js", "renewals.js", "courses_offers.js", "courses_overview.js", "courses.js", "import.js", "dashboard.js", "directory.js", "people.js", "deliveries.js", "podcast.js", "app.js"}; !slices.Equal(srcs, want) {
		t.Fatalf("scripts %v, want %v", srcs, want)
	}
	if strings.Contains(readUI(t, "app.js"), "emailsLater") {
		t.Error("the Emails stub is still in app.js")
	}
}
