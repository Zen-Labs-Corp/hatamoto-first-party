package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func directoryTestContent() map[string]any {
	return map[string]any{
		"mode": "public", "title": "Directory", "query": "timber", "count": 50, "count_text": "50 members match", "page": 2, "pages": 3, "has_pages": true,
		"filters": []map[string]any{{"key": "f1", "label": "Sector", "selected": "merchant",
			"options": []map[string]any{{"value": "merchant", "label": "Merchant"}, {"value": "maker", "label": "Maker"}}}},
		"letters":     []map[string]any{{"letter": "H", "href": "/directory?letter=H", "on": false}, {"letter": "T", "href": "/directory?letter=T", "on": true}},
		"results":     []map[string]any{{"slug": "oak-co", "name": "Oak Co", "initials": "OC", "line": "Merchant", "since": 2019, "href": "/directory?member=oak-co"}},
		"pages_links": []map[string]any{{"n": 1, "href": "/directory?f1=merchant&q=timber", "on": false}, {"n": 2, "href": "/directory?f1=merchant&page=2&q=timber", "on": true}},
		"prev_href":   "/directory?f1=merchant&q=timber", "next_href": "/directory?f1=merchant&page=3&q=timber",
	}
}

func TestDirectorySectionNoJS(t *testing.T) {
	out := renderSection(t, "members_directory", directoryTestContent())
	for _, want := range []string{
		`<form method="get" action="/directory">`, `name="q"`, `name="f1"`, `<option value="merchant" selected>`,
		`href="/directory?letter=H"`, `href="/directory?f1=merchant&amp;page=3&amp;q=timber"`, `href="/directory?member=oak-co"`, "50 members match",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "<script") {
		t.Error("section has a script")
	}
	if strings.Contains(renderSection(t, "members_directory", map[string]any{}), "<form") {
		t.Error("directory off must render nothing")
	}
	locked := renderSection(t, "members_directory", map[string]any{"mode": "members", "locked": true, "signin_url": "/signin?from=/directory"})
	if strings.Contains(locked, "<form") || !strings.Contains(locked, "/signin") {
		t.Errorf("locked view wrong: %s", locked)
	}
}

func TestProfileSection(t *testing.T) {
	out := renderSection(t, "members_profile", map[string]any{
		"name": "Oak Co", "tier": "Business", "since": 2019, "current": true, "members_only_hidden": true, "signin_url": "/signin",
		"fields": []map[string]any{{"label": "Site", "value": "https://oak.example", "kind": "url"}, {"label": "Town", "value": "Leeds", "kind": "text"}},
	})
	for _, want := range []string{`<a href="https://oak.example" rel="nofollow ugc">`, "Leeds", "Some details are for signed-in members.", `href="/signin"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	gone := renderSection(t, "members_profile", map[string]any{"not_listed": true})
	if !strings.Contains(gone, "Not a current member") || strings.Contains(gone, "<dl>") {
		t.Errorf("not_listed view wrong: %s", gone)
	}
}

// The host decodes the content from JSON, so every number reaches the template
// as float64. The section must still render, and show the pager, for pages > 1.
func TestDirectorySectionRendersWithJSONNumbers(t *testing.T) {
	raw, err := json.Marshal(directoryTestContent())
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if _, ok := c["pages"].(float64); !ok {
		t.Fatalf("pages is %T, want float64", c["pages"])
	}
	out := renderSection(t, "members_directory", c)
	if !strings.Contains(out, `class="hm-dir-pages"`) || !strings.Contains(out, `rel="next"`) {
		t.Errorf("pager missing:\n%s", out)
	}
	c["has_pages"] = false
	if strings.Contains(renderSection(t, "members_directory", c), `class="hm-dir-pages"`) {
		t.Error("a single page must not show the pager")
	}
}
