package main

import (
	"testing"

	"hatamoto.dev/sdk"
)

const (
	orchardEntry = `{"id":"e1","schema_slug":"listing","name":"4 Orchard Row","status":"published","url":"https://site.example/entries/orchard-row","attributes":{"contact":["c1"]}}`
	personJo     = `{"id":"c1","schema_slug":"person","name":"Jo","status":"published","attributes":{"email":"jo@example.com"}}`
)

// entryHost answers entities.get from path and id tables.
func entryHost(t *testing.T, paths, ids map[string]string, ownerEmail string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"owner_email":"` + ownerEmail + `"}`
	h.entities = func(fn string, a map[string]any) (string, error) {
		if p, ok := a["path"].(string); ok {
			if body, ok := paths[p]; ok {
				return body, nil
			}
		}
		if id, ok := a["id"].(string); ok {
			if body, ok := ids[id]; ok {
				return body, nil
			}
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entity"}
	}
	return h
}

func TestRouteForSourcePaths(t *testing.T) {
	paths := map[string]string{"/entries/orchard-row": orchardEntry}
	ids := map[string]string{"c1": personJo}
	cases := []struct {
		name, path string
		kind, to   string
		lookups    int // expected entities.get calls
	}{
		{"plain path", "/entries/orchard-row", "contact", "jo@example.com", 2},
		{"full url keeps only the path", "https://other.example/entries/orchard-row?utm=x#top", "contact", "jo@example.com", 2},
		{"trailing slash", "/entries/orchard-row/", "contact", "jo@example.com", 2},
		{"query", "/entries/orchard-row?a=b", "contact", "jo@example.com", 2},
		{"empty", "", "owner", "owner@example.com", 0},
		{"front page", "/", "owner", "owner@example.com", 0},
		{"scheme-relative", "//other.example", "owner", "owner@example.com", 0},
		{"dot dot", "/entries/../admin", "owner", "owner@example.com", 0},
		{"encoded dot dot", "/entries/%2e%2e/admin", "owner", "owner@example.com", 0},
		{"double slash", "/entries//x", "owner", "owner@example.com", 0},
		{"control char", "/entries/a\nb", "owner", "owner@example.com", 0},
		{"backslash", `/entries\orchard-row`, "owner", "owner@example.com", 0},
		{"script scheme", "javascript:alert(1)", "owner", "owner@example.com", 0},
		{"too long", "/" + string(make([]byte, 600)), "owner", "owner@example.com", 0},
		{"a page", "/about", "owner", "owner@example.com", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := entryHost(t, paths, ids, "owner@example.com")
			rt, _ := routeFor(loadSettings(), c.path, "")
			if rt.Kind != c.kind || rt.To != c.to {
				t.Errorf("route = %+v, want %s %s", rt, c.kind, c.to)
			}
			if len(h.entityCalls) != c.lookups {
				t.Errorf("%d entities.get calls, want %d", len(h.entityCalls), c.lookups)
			}
		})
	}
}

func TestRouteForEntryAndContactGates(t *testing.T) {
	entry := func(schema, status, attrs string) string {
		return `{"id":"e1","schema_slug":"` + schema + `","name":"4 Orchard Row","status":"` + status + `","attributes":` + attrs + `}`
	}
	person := func(status, attrs string) string {
		return `{"id":"c1","schema_slug":"person","status":"` + status + `","attributes":` + attrs + `}`
	}
	cases := []struct {
		name, entry, contact string
		kind                 string
	}{
		{"published with contact", entry("listing", "published", `{"contact":["c1"]}`), person("published", `{"email":"jo@example.com"}`), "contact"},
		{"other content type", entry("page", "published", `{"contact":["c1"]}`), personJo, "owner"},
		{"draft entry", entry("listing", "draft", `{"contact":["c1"]}`), personJo, "owner"},
		{"no contact attr", entry("listing", "published", `{}`), personJo, "owner"},
		{"contact as string", entry("listing", "published", `{"contact":"c1"}`), personJo, "owner"},
		{"empty contact list", entry("listing", "published", `{"contact":[]}`), personJo, "owner"},
		{"contact object list", entry("listing", "published", `{"contact":[{"id":"c1"}]}`), personJo, "owner"},
		{"draft contact", entry("listing", "published", `{"contact":["c1"]}`), person("draft", `{"email":"jo@example.com"}`), "owner"},
		{"bad email", entry("listing", "published", `{"contact":["c1"]}`), person("published", `{"email":"bad"}`), "owner"},
		{"display name email", entry("listing", "published", `{"contact":["c1"]}`), person("published", `{"email":"Jo <jo@example.com>"}`), "owner"},
		{"missing email", entry("listing", "published", `{"contact":["c1"]}`), person("published", `{}`), "owner"},
		{"contact gone", entry("listing", "published", `{"contact":["c2"]}`), personJo, "owner"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := entryHost(t, map[string]string{"/entries/orchard-row": c.entry}, map[string]string{"c1": c.contact}, "owner@example.com")
			rt, _ := routeFor(loadSettings(), "/entries/orchard-row", "")
			want := "owner@example.com"
			if c.kind == "contact" {
				want = "jo@example.com"
			}
			if rt.Kind != c.kind || rt.To != want {
				t.Errorf("route = %+v, want %s %s", rt, c.kind, want)
			}
			if len(h.entityCalls) > 2 {
				t.Errorf("%d entities.get calls", len(h.entityCalls))
			}
		})
	}
}

func TestRouteForBlankOwnerIsNone(t *testing.T) {
	h := entryHost(t, map[string]string{}, map[string]string{}, "")
	rt, e := routeFor(loadSettings(), "/about", "")
	if rt.Kind != "none" || rt.To != "" || e != nil {
		t.Errorf("route = %+v entry %v", rt, e)
	}
	_ = h
}

func TestRouteForHostUnavailable(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	rt, _ := routeFor(loadSettings(), "/entries/orchard-row", "")
	if rt.Kind != "owner" || rt.To != "owner@example.com" {
		t.Errorf("route = %+v", rt)
	}
}

func TestRouteForEntityID(t *testing.T) {
	entryHost(t, map[string]string{"/entries/orchard-row": orchardEntry}, map[string]string{"c1": personJo}, "")
	rt, e := routeFor(loadSettings(), "/entries/orchard-row", "")
	if rt.EntityID != "e1" || rt.ContactID != "c1" || e == nil || e.Name != "4 Orchard Row" {
		t.Errorf("route = %+v entry %+v", rt, e)
	}
}
