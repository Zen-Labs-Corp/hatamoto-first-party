package main

import (
	"slices"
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

// rating and reviews are sort options only when the section lists them; the
// default list stays the four realty orders.
func TestParseSortExtrasOnlyWhenListed(t *testing.T) {
	for name, c := range map[string]struct {
		in    any
		sorts []string
		def   string
	}{
		"absent":      {nil, sortIDs, "newest"},
		"default":     {map[string]any{"options": []any{}}, sortIDs, "newest"},
		"listed":      {map[string]any{"options": []any{"rating", "reviews", "newest"}}, []string{"rating", "reviews", "newest"}, "newest"},
		"listed def":  {map[string]any{"options": []any{"newest", "rating"}, "default": "rating"}, []string{"newest", "rating"}, "rating"},
		"only extras": {map[string]any{"options": []any{"reviews"}}, []string{"reviews"}, "reviews"},
		"unknown":     {map[string]any{"options": []any{"best"}}, sortIDs, "newest"},
	} {
		sorts, def := parseSort(c.in)
		if !slices.Equal(sorts, c.sorts) || def != c.def {
			t.Errorf("%s: %v %q, want %v %q", name, sorts, def, c.sorts, c.def)
		}
	}
	spec := parseSpec(nil, defaultSettings())
	if q := readQuery(map[string]string{"sort": "rating"}, spec, nil); q.Sort != "newest" {
		t.Errorf("unlisted rating accepted: %q", q.Sort)
	}
	spec = parseSpec(map[string]any{"sort": map[string]any{"options": []any{"newest", "rating"}}}, defaultSettings())
	if q := readQuery(map[string]string{"sort": "rating"}, spec, nil); q.Sort != "rating" {
		t.Errorf("listed rating refused: %q", q.Sort)
	}
}
