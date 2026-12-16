package main

import (
	"errors"
	"testing"
	"time"
)

const spacesJSON = `{"items":[
 {"slug":"the-cellar","name":"The Cellar","status":"published","path":"/private-dining/the-cellar","url":"https://example.com/private-dining/the-cellar","sort_order":2,
  "attributes":{"area_code":"cellar","seated":14,"standing":20,"minimum_spend":"700.00","summary":"Vaulted room","exclusive":true,"gallery":["/img/cellar.jpg"]}},
 {"slug":"the-loft","name":"The Loft","status":"published","path":"/private-dining/the-loft","sort_order":1,
  "attributes":{"area_code":"loft","seated":8,"minimum_spend":"450.50","gallery":["javascript:alert(1)"]}},
 {"slug":"no-area","name":"No area","status":"published","attributes":{"seated":4}},
 {"slug":"bad-area","name":"Bad area","status":"published","attributes":{"area_code":"Bad Code!"}}
],"next_cursor":null}`

func spaceHost(t *testing.T, body string) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return body, nil }
	invalidateSpaces()
	t.Cleanup(invalidateSpaces)
	origNow := menuNow
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	menuNow = func() time.Time { return now }
	t.Cleanup(func() { menuNow = origNow })
	return h
}

func TestSpaceFuncsFields(t *testing.T) {
	spaceHost(t, spacesJSON)
	gen, err := spaceCardsFunc(rawArgs("gen"))
	if err != nil || gen == "" {
		t.Fatalf("gen = %q, %v", gen, err)
	}
	if got, err := spaceCardsFunc(rawArgs(gen, "count")); got != "2" || err != nil {
		t.Fatalf("count = %q, %v; want 2 (entries without a valid area code are skipped)", got, err)
	}
	for _, c := range []struct {
		i     int
		field string
		want  string
	}{
		{0, "name", "The Loft"}, // sort_order 1 first
		{0, "minimum_spend", "€450.50"},
		{0, "photo", ""}, // unsafe URL dropped
		{0, "standing", ""},
		{0, "exclusive", ""},
		{0, "url", "/private-dining/the-loft"},
		{1, "name", "The Cellar"},
		{1, "seated", "14"},
		{1, "standing", "20"},
		{1, "minimum_spend", "€700"},
		{1, "summary", "Vaulted room"},
		{1, "photo", "/img/cellar.jpg"},
		{1, "exclusive", "1"},
		{1, "url", "https://example.com/private-dining/the-cellar"},
		{1, "enquire_href", "/enquire?space=the-cellar"},
		{1, "nope", ""},
		{2, "name", ""},
	} {
		got, err := spaceFunc(rawArgs(gen, c.i, c.field))
		if err != nil || got != c.want {
			t.Errorf("space %d %s = %q, %v; want %q", c.i, c.field, got, err, c.want)
		}
	}
}

func TestSpaceFuncsUnknownGenFails(t *testing.T) {
	spaceHost(t, spacesJSON)
	if got, err := spaceFunc(rawArgs("deadbeef", 0, "name")); got != "" || !errors.Is(err, errSpacesChanged) {
		t.Errorf("space with an unknown gen = %q, %v; want errSpacesChanged", got, err)
	}
	if got, err := spaceCardsFunc(rawArgs("deadbeef", "count")); got != "" || !errors.Is(err, errSpacesChanged) {
		t.Errorf("count with an unknown gen = %q, %v; want errSpacesChanged", got, err)
	}
}

func TestSpaceFuncsEmptyAndHostError(t *testing.T) {
	spaceHost(t, `{"items":[],"next_cursor":null}`)
	gen, _ := spaceCardsFunc(rawArgs("gen"))
	if got, err := spaceCardsFunc(rawArgs(gen, "count")); got != "" || err != nil {
		t.Errorf("empty count = %q, %v; want empty success", got, err)
	}
	h := spaceHost(t, "")
	h.entities = func(string, map[string]any) (string, error) { return "", errors.New("unavailable") }
	if got, err := spaceCardsFunc(rawArgs("gen")); got != "" || err == nil {
		t.Errorf("gen on a host error = %q, %v; want an error", got, err)
	}
}

func TestSpaceCardsCap(t *testing.T) {
	var list []spaceView
	for i := 0; i < 30; i++ {
		list = append(list, spaceView{Slug: "s", Name: "S"})
	}
	spaceHost(t, spacesJSON)
	spaceLoader = func() ([]spaceView, error) { return list, nil }
	t.Cleanup(func() { spaceLoader = listSpaces })
	gen, _ := spaceCardsFunc(rawArgs("gen"))
	if got, _ := spaceCardsFunc(rawArgs(gen, "count")); got != "24" {
		t.Errorf("count = %q, want the cap 24", got)
	}
	if got, _ := spaceFunc(rawArgs(gen, 24, "name")); got != "" {
		t.Errorf("space 24 = %q, want past the cap", got)
	}
}

func TestSpaceBySlugPublishedOnly(t *testing.T) {
	spaceHost(t, spacesJSON)
	if s, ok, err := spaceBySlug("the-cellar"); err != nil || !ok || s.AreaCode != "cellar" || !s.Exclusive {
		t.Errorf("spaceBySlug = %+v, %v, %v", s, ok, err)
	}
	if _, ok, err := spaceBySlug("nope"); err != nil || ok {
		t.Errorf("unknown slug = %v, %v", ok, err)
	}
	if _, ok, _ := spaceBySlug("no-area"); ok {
		t.Error("a space without an area code was found")
	}
}
