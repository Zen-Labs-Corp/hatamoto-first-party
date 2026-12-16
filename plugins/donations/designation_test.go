package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func entityHost(t *testing.T, answers map[string]string) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		p, _ := a["path"].(string)
		if ans, ok := answers[p]; ok {
			return ans, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entry"}
	}
	return h
}

func TestResolveDesignation(t *testing.T) {
	roof := `{"schema_slug":"campaign","name":"  Roof\u0007 fund ","attributes":{"goal_amount":5000}}`
	cases := []struct {
		name     string
		settings string
		raw      string
		answers  map[string]string
		want     designation
		ok       bool
	}{
		{"empty", `{}`, "", nil, designation{"fund", "where_most_needed", "Where most needed"}, true},
		{"default fund by slug", `{}`, "fund:where_most_needed", nil, designation{"fund", "where_most_needed", "Where most needed"}, true},
		{"known fund", `{"funds":[{"slug":"roof","label":"Roof repair"}]}`, "fund:roof", nil, designation{"fund", "roof", "Roof repair"}, true},
		{"unknown fund", `{}`, "fund:nope", nil, designation{}, false},
		{"page refused", `{}`, "/about", map[string]string{"/about": `{"schema_slug":"page","name":"About","attributes":{"goal_amount":1}}`}, designation{}, false},
		{"post refused", `{}`, "/news/a", map[string]string{"/news/a": `{"schema_slug":"post","name":"A","attributes":{"gift_examples":[]}}`}, designation{}, false},
		{"goal entry", `{}`, "/appeals/roof", map[string]string{"/appeals/roof": roof}, designation{"entry", "/appeals/roof", "Roof fund"}, true},
		{"gift examples entry", `{}`, "/appeals/x", map[string]string{"/appeals/x": `{"schema_slug":"campaign","name":"X","attributes":{"gift_examples":[1]}}`}, designation{"entry", "/appeals/x", "X"}, true},
		{"entry without attributes", `{}`, "/appeals/x", map[string]string{"/appeals/x": `{"schema_slug":"campaign","name":"X","attributes":{"summary":"s"}}`}, designation{}, false},
		{"types match", `{"designation_types":["project"]}`, "/p/a", map[string]string{"/p/a": `{"schema_slug":"project","name":"A","attributes":{}}`}, designation{"entry", "/p/a", "A"}, true},
		{"types do not match", `{"designation_types":["project"]}`, "/p/a", map[string]string{"/p/a": `{"schema_slug":"campaign","name":"A","attributes":{"goal_amount":1}}`}, designation{}, false},
		{"not found", `{}`, "/missing", nil, designation{}, false},
		{"double slash", `{}`, "//evil.example", map[string]string{"//evil.example": roof}, designation{}, false},
		{"dot dot", `{}`, "/a/../b", map[string]string{"/a/../b": roof}, designation{}, false},
		{"query", `{}`, "/a?x=1", map[string]string{"/a?x=1": roof}, designation{}, false},
		{"relative", `{}`, "appeals/roof", map[string]string{"appeals/roof": roof}, designation{}, false},
		{"too long", `{}`, "/" + strings.Repeat("a", 300), map[string]string{"/" + strings.Repeat("a", 300): roof}, designation{}, false},
		{"empty name", `{}`, "/a", map[string]string{"/a": `{"schema_slug":"campaign","name":" ","attributes":{"goal_amount":1}}`}, designation{}, false},
	}
	for _, c := range cases {
		h := entityHost(t, c.answers)
		h.settings = c.settings
		s, _ := loadSettings()
		got, ok := resolveDesignation(s, c.raw)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: got %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestResolveDesignationHostError(t *testing.T) {
	newFakeHost(t) // entities nil: every entities call fails as unavailable
	if d, ok := resolveDesignation(defaultSettings(), "/appeals/roof"); ok {
		t.Errorf("host error accepted: %+v", d)
	}
	if d, ok := resolveDesignation(defaultSettings(), ""); !ok || d.Ref != "where_most_needed" {
		t.Errorf("default fund needs no host: %+v, %v", d, ok)
	}
}

func TestLabelCapped(t *testing.T) {
	h := entityHost(t, map[string]string{"/a": `{"schema_slug":"campaign","name":"` + strings.Repeat("é", 200) + `","attributes":{"goal_amount":1}}`})
	_ = h
	d, ok := resolveDesignation(defaultSettings(), "/a")
	if !ok || len([]rune(d.Label)) != 120 {
		t.Errorf("label %d runes, ok %v", len([]rune(d.Label)), ok)
	}
}
