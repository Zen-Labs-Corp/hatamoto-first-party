package main

import (
	"slices"
	"strings"
	"testing"
)

func TestSuggestKeysNarrowOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want []string
	}{
		{"default", `{}`, suggestAllow},
		{"empty", `{"suggest_fields":""}`, suggestAllow},
		{"typo gives none", `{"suggest_fields":"opening_hours"}`, nil},
		{"narrowed", `{"suggest_fields":"phone, website,name,address"}`, []string{"phone", "website"}},
		{"suggestAllow order", `{"suggest_fields":"website,phone"}`, []string{"phone", "website"}},
		{"hours renamed", `{"hours_attr":"opening"}`, without(suggestAllow, "hours")},
		{"summary renamed", `{"summary_attr":"intro"}`, without(suggestAllow, "summary")},
		{"categories renamed", `{"category_attr":"tags"}`, without(suggestAllow, "categories")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newFakeHost(t)
			h.settings = tc.json
			if got := suggestKeys(loadSettings()); !slices.Equal(got, tc.want) {
				t.Errorf("suggestKeys = %v, want %v", got, tc.want)
			}
		})
	}
}

func without(list []string, drop string) []string {
	var out []string
	for _, k := range list {
		if k != drop {
			out = append(out, k)
		}
	}
	return out
}

func TestFilterSuggestDropsUnknown(t *testing.T) {
	s := defaultSettings()
	got := filterSuggest(s, map[string]any{
		"name": "x", "slug": "x", "status": "published", "address_line": "1 High St", "latitude": 51.5,
		"phone": "01234 567890", "categories": []any{"c1"},
	})
	if len(got) != 2 || got["phone"] == nil || got["categories"] == nil {
		t.Errorf("filterSuggest = %v", got)
	}
}

func TestNoSuggestFieldsMeansNoEditForm(t *testing.T) {
	h, key := editHost(t, "true")
	h.settings = `{"suggest_fields":"opening_hours"}`
	out, _ := searchPage(dashCtx(editToken(key, "p1"), true, dashBlock("")))
	if html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content); strings.Contains(html, "lst-dash-edit-form") {
		t.Error("an edit form is shown with no suggestible field")
	}
	if got := filterSuggest(loadSettings(), map[string]any{"phone": "01234 567890"}); len(got) != 0 {
		t.Errorf("filterSuggest = %v, want nothing", got)
	}
}
