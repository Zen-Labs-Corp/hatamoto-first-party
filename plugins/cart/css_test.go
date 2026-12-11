package main

import (
	"regexp"
	"strings"
	"testing"
)

// The stylesheet styles cart classes only, each a name of CONTRACT.md, and
// stays small and theme-neutral.
func TestPluginCSSClasses(t *testing.T) {
	css := readFile(t, "assets/plugin.css")
	contract := readFile(t, "CONTRACT.md")
	if len(css) >= 4096 {
		t.Errorf("plugin.css is %d bytes, want under 4 KiB", len(css))
	}
	for _, bad := range []string{"url(", "@import", "http", "!important"} {
		if strings.Contains(strings.ToLower(css), bad) {
			t.Errorf("plugin.css contains %q", bad)
		}
	}
	var selectors []string
	for _, rule := range strings.Split(css, "}") {
		if i := strings.Index(rule, "{"); i >= 0 {
			selectors = append(selectors, rule[:i])
		}
	}
	class := regexp.MustCompile(`\.([A-Za-z0-9_-]+)`)
	count := 0
	for _, sel := range selectors {
		for _, m := range class.FindAllStringSubmatch(sel, -1) {
			count++
			c := m[1]
			if !strings.HasPrefix(c, "cart") && !strings.HasPrefix(c, "is-") {
				t.Errorf("selector %q: class %q is not a cart class", strings.TrimSpace(sel), c)
			}
			if !strings.Contains(contract, "`"+c+"`") {
				t.Errorf("class %q is not in CONTRACT.md", c)
			}
		}
	}
	if count < 8 {
		t.Errorf("%d class selectors, want at least 8", count)
	}
}

// The current order step is told apart by its border and weight. Step text is
// never dimmed or recoloured: it keeps the theme's colour and its contrast.
func TestCartStepsKeepTextContrast(t *testing.T) {
	step := regexp.MustCompile(`\.cart-step(\.|,|\s|$)`)
	text := regexp.MustCompile(`opacity|[{;]\s*color:`)
	seen := 0
	for _, rule := range strings.Split(readFile(t, "assets/plugin.css"), "}") {
		i := strings.Index(rule, "{")
		if i < 0 || !step.MatchString(rule[:i]) {
			continue
		}
		seen++
		if text.MatchString(rule[i:]) {
			t.Errorf("rule %q dims or recolours the text", strings.TrimSpace(rule))
		}
	}
	if seen != 2 {
		t.Errorf("%d .cart-step rules, want 2", seen)
	}
}

// A notice that takes focus shows where focus is, whatever the theme does.
func TestCartNoticeFocusOutline(t *testing.T) {
	want := ".cart-notice[tabindex]:focus{outline:2px solid currentColor;outline-offset:2px}"
	if !strings.Contains(readFile(t, "assets/plugin.css"), want) {
		t.Errorf("plugin.css lacks %q", want)
	}
}

// The option groups and the pairs table of the buy box have base styles, so
// they look like the single-option radios under a theme that styles only those.
// An unavailable value is struck through, never dimmed: its text keeps contrast.
func TestBuyBoxOptionStyles(t *testing.T) {
	css := readFile(t, "assets/plugin.css")
	for _, want := range []string{
		".cart-opt{border:0", ".cart-opt__group{display:flex", ".cart-opt__value{", ".cart-opt__value.is-unavailable{text-decoration:line-through}",
		".cart-pairs{border-collapse:collapse", ".cart-pairs th,.cart-pairs td{",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("plugin.css lacks %q", want)
		}
	}
	for _, rule := range strings.Split(css, "}") {
		if strings.Contains(rule, "is-unavailable") && strings.Contains(rule, "opacity") {
			t.Errorf("unavailable values are dimmed: %q", rule)
		}
	}
}
