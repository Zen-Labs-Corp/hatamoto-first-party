package main

import (
	"strings"
	"testing"
)

// Sort options never carry a parent; the sort select stays plain.
func TestSortSelectHasNoParentBranch(t *testing.T) {
	c := sampleLst()
	c["sorts"] = []map[string]any{{"v": "newest", "l": "Newest", "sel": false, "p": "Brand A"}}
	html := renderSection(t, "listing_search", map[string]any{"lst": c})
	if !strings.Contains(html, `<option value="newest">Newest</option>`) || strings.Contains(html, "data-parent=\"Brand A\">Newest") {
		t.Errorf("sort select renders a parent: %s", html)
	}
}
