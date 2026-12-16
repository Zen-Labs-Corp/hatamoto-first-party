package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// readUI reads a file of ui/ only.
func readUI(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("ui/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The admin page runs under a strict CSP: no inline script or style, no HTML
// from strings, no navigation, no network.
func TestUIHasNoInlineCodeOrMarkupInjection(t *testing.T) {
	banned := []string{
		"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function",
		" style=", `setAttribute("style"`, `setAttribute('style'`, ".style.", ".style[", "cssText",
		"onclick=", "onload=", "onchange=", "<style", "<a ", "javascript:", "fetch(", "XMLHttpRequest",
		" download=", ".download", "location.href", "window.open",
	}
	for _, name := range []string{"index.html", "app.js", "app.css"} {
		src := readUI(t, name)
		for _, b := range banned {
			if strings.Contains(src, b) {
				t.Errorf("ui/%s contains %q", name, b)
			}
		}
	}
	for _, name := range []string{"index.html", "app.css"} {
		if m := regexp.MustCompile(`https?://[^"')\s]*`).FindString(readUI(t, name)); m != "" {
			t.Errorf("ui/%s loads or links %q", name, m)
		}
	}
}

func TestUIIndexLoadsOnlyBridgeAndApp(t *testing.T) {
	html := readUI(t, "index.html")
	var srcs []string
	for _, m := range regexp.MustCompile(`<script[^>]*>`).FindAllString(html, -1) {
		s := regexp.MustCompile(`src="([^"]*)"`).FindStringSubmatch(m)
		if s == nil {
			t.Fatalf("inline script %q", m)
		}
		srcs = append(srcs, s[1])
	}
	if len(srcs) != 2 || srcs[0] != "/plugin-ui/_sdk/bridge.js" || srcs[1] != "app.js" {
		t.Fatalf("scripts %v", srcs)
	}
}

// The page ships one stylesheet of its own: the frame cannot reach the admin
// tokens, so app.css carries them.
func TestUIHasOneOwnStylesheet(t *testing.T) {
	links := regexp.MustCompile(`<link[^>]*>`).FindAllString(readUI(t, "index.html"), -1)
	if len(links) != 1 || !strings.Contains(links[0], `href="app.css"`) {
		t.Fatalf("links %v", links)
	}
	css := readUI(t, "app.css")
	for _, bad := range []string{"100vh", "height: 100%"} {
		if strings.Contains(css, bad) {
			t.Errorf("ui/app.css contains %q", bad)
		}
	}
}

func TestUIHasTabsAndColumns(t *testing.T) {
	html := readUI(t, "index.html")
	for _, id := range []string{"tab-inventory", "tab-enquiries", "tab-map", "tab-alerts"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks the %s button", id)
		}
	}
	if m := regexp.MustCompile(`<button id="tab-alerts"[^>]*>`).FindString(html); !strings.Contains(m, "hidden") || strings.Contains(m, "disabled") {
		t.Errorf("tab-alerts must start hidden (the owner sees it) and not disabled: %q", m)
	}
	if m := regexp.MustCompile(`<button id="tab-enquiries"[^>]*>`).FindString(html); m == "" || strings.Contains(m, "disabled") {
		t.Errorf("tab-enquiries must be enabled: %q", m)
	}
	for _, h := range []string{"Entry", "Status", "Price", "Days listed", "Enquiries", "Booked", "Alert matches", "State", "Attempts", "Next try"} {
		if !strings.Contains(html, "<th>"+h+"</th>") {
			t.Errorf("ui/index.html lacks the %q column", h)
		}
	}
	for _, id := range []string{"q", "status", "market", "export", "rows", "footer", "pager", "csv", "notice",
		"panel-enquiries", "enq-status", "enq-entry", "enq-rows", "enq-export", "enq-csv", "enq-notice",
		"panel-alerts", "alerts-rows", "alerts-counts", "alerts-pager", "panel-map", "map-geocoder", "map-counts", "map-rows", "map-queue-all"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks #%s", id)
		}
	}
}

func TestUIHasSuggestTabs(t *testing.T) {
	html := readUI(t, "index.html")
	for _, id := range []string{"tab-edits", "tab-submissions"} {
		m := regexp.MustCompile(`<button id="` + id + `"[^>]*>`).FindString(html)
		if m == "" || !strings.Contains(m, "hidden") || strings.Contains(m, "disabled") {
			t.Errorf("%s must exist, start hidden and not disabled: %q", id, m)
		}
	}
	for _, id := range []string{"panel-edits", "edits-off", "edits-switch", "edits", "edits-rows", "edits-pager",
		"panel-submissions", "subs-switch", "subs", "subs-rows", "subs-pager"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks #%s", id)
		}
	}
	for _, h := range []string{"Change", "From", "Sent", "Actions", "Name", "Details", "Possible duplicate"} {
		if !strings.Contains(html, "<th>"+h+"</th>") {
			t.Errorf("ui/index.html lacks the %q column", h)
		}
	}
}
