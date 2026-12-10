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
