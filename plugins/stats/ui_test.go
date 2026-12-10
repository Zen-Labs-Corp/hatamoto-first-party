package main

import (
	"os"
	"regexp"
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

// The admin page runs under a strict CSP: no inline script or style, no HTML
// from strings, no navigation.
func TestUIHasNoInlineCodeOrMarkupInjection(t *testing.T) {
	banned := []string{
		"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function",
		" style=", `setAttribute("style"`, `setAttribute('style'`, ".style.", ".style[", "cssText",
		"onclick=", "onload=", "onchange=", "<style", "<a ", "javascript:", "fetch(", "XMLHttpRequest",
	}
	for _, name := range []string{"index.html", "app.js", "app.css"} {
		src := readUI(t, name)
		for _, b := range banned {
			if strings.Contains(src, b) {
				t.Errorf("ui/%s contains %q", name, b)
			}
		}
	}
	for _, rx := range []string{`https?://[^"')\s]*`} {
		for _, name := range []string{"index.html", "app.css"} {
			if m := regexp.MustCompile(rx).FindString(readUI(t, name)); m != "" {
				t.Errorf("ui/%s loads or links %q", name, m)
			}
		}
	}
}

func TestIndexLoadsOnlyBridgeAndApp(t *testing.T) {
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
	if !strings.Contains(html, "Stored: install ID, version, channel, day; with detailed reports also OS, architecture, plugin and theme names and versions, health counts, on/off feature flags and a language-count bucket, and the site address (domain or public IP) when the install sends it. The address a ping comes from is never stored.") {
		t.Fatal("storage footer missing")
	}
	if !strings.Contains(html, `<option value="365" selected>`) || strings.Count(html, " selected>") != 1 {
		t.Fatal("12 months must be the default")
	}
}

func TestUIRolesNotSet(t *testing.T) {
	if _, ok := loadManifest(t).UI["roles"]; ok {
		t.Fatal("ui.roles must stay absent (owner only)")
	}
}

// Long version labels are cut with an ellipsis; the full text goes in a <title>
// child set through textContent.
func TestUITruncatesLongLabelsWithATitle(t *testing.T) {
	js := readUI(t, "app.js")
	for _, want := range []string{"MAX_LABEL", "…", `svg("title", {}, text)`, "label(0, y + 15, b.label)"} {
		if !strings.Contains(js, want) {
			t.Errorf("ui/app.js lacks %q", want)
		}
	}
	if strings.Contains(js, `class: "label" }, b.label`) {
		t.Error("bar labels are drawn untruncated")
	}
}

// The trend line, its axes and points carry literal colour fallbacks, so they
// stay visible when no design tokens are loaded.
func TestUITrendDrawsWithoutTokens(t *testing.T) {
	css := readUI(t, "app.css")
	for _, want := range []string{
		".chart .line { fill: none; stroke: var(--color-accent, #",
		".chart .axis { stroke: var(--color-hai, #",
		".chart .point { fill: var(--color-accent, #",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("ui/app.css lacks %q", want)
		}
	}
	if !strings.Contains(readUI(t, "app.js"), `class: "point"`) {
		t.Error("trend points are not drawn")
	}
}

// Core serves no stable design-token stylesheet to plugin pages, so the page
// links none and every colour variable carries a literal fallback.
func TestUIColoursHaveFallbacks(t *testing.T) {
	if strings.Contains(readUI(t, "index.html"), "tokens.css") {
		t.Error("index.html links a tokens stylesheet core does not serve")
	}
	if bare := regexp.MustCompile(`var\(--[a-z-]+\)`).FindString(readUI(t, "app.css")); bare != "" {
		t.Errorf("ui/app.css uses %q without a fallback", bare)
	}
}

// The trend has one short month label per month, placed on the time axis.
func TestUITrendLabelsOncePerMonth(t *testing.T) {
	js := readUI(t, "app.js")
	for _, want := range []string{"function monthTicks", `month: "short"`, "MIN_GAP"} {
		if !strings.Contains(js, want) {
			t.Errorf("ui/app.js lacks %q", want)
		}
	}
	if strings.Contains(js, "lastMonth") {
		t.Error("labels are placed at the first point of each month again")
	}
}

// Core's plugin card already shows ui.title, so the page has no heading of its own above the selector.
func TestUIHasNoDuplicateTitle(t *testing.T) {
	if strings.Contains(readUI(t, "index.html"), "<h1") {
		t.Error("index.html repeats the card title in an h1")
	}
	if !strings.Contains(readUI(t, "app.css"), ".head { display: flex; justify-content: flex-end;") {
		t.Error("the window selector is not aligned right")
	}
}

// The detailed panels exist, show the empty state, and are built with textContent only.
func TestUIDetailedPanels(t *testing.T) {
	html, js := readUI(t, "index.html"), readUI(t, "app.js")
	for _, id := range []string{"detailed-line", "plugins", "themes", "errors", "health", "features-line", "features", "self-built"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("index.html lacks #%s", id)
		}
	}
	if h, f, s := strings.Index(html, `id="health"`), strings.Index(html, `id="features"`), strings.Index(html, `id="sites"`); !(h < f && f < s) {
		t.Error("#features must sit after #health and before #sites")
	}
	if !strings.Contains(html, "<h2>Features in use</h2>") {
		t.Error("index.html lacks the Features in use heading")
	}
	for _, want := range []string{`$("#features")`, "f.reports > 0"} {
		if !strings.Contains(js, want) {
			t.Errorf("ui/app.js lacks %q", want)
		}
	}
	for _, id := range []string{"sites"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("index.html lacks #%s", id)
		}
	}
	// Sites sits after the detailed section, so it shows without detailed reports.
	body, sites := strings.Index(html, `id="detailed-body"`), strings.Index(html, `id="sites"`)
	if end := strings.Index(html[body:], "</section>"); sites < body+end {
		t.Error("#sites is inside the detailed section")
	}
	if !strings.Contains(html, "<h2>Active installs (last 30 days)</h2>") {
		t.Error("index.html lacks the active installs heading")
	}
	for _, want := range []string{"No active installs in the last 30 days.", "Active installs could not be loaded.", `"(no address)"`, `$("#sites")`} {
		if !strings.Contains(js, want) {
			t.Errorf("ui/app.js lacks %q", want)
		}
	}
	if i, j := strings.Index(js, "  detailed(o);"), strings.Index(js, `$("#sites")`); j < i || strings.Contains(js[i:j], "return") {
		t.Error("sites must render after detailed(o), unconditionally")
	}
	for _, want := range []string{"No detailed reports yet.", "Detailed reports could not be loaded.", "if (o.detailed_unavailable)", "! jump (", "(names not sent)", "function renderTable"} {
		if !strings.Contains(js, want) {
			t.Errorf("ui/app.js lacks %q", want)
		}
	}
}
