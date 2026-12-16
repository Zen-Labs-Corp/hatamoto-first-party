package main

import (
	"errors"
	"testing"
	"time"
)

const experiencesJSON = `{"items":[
 {"slug":"late","name":"Late supper","status":"published","path":"/experiences/late","sort_order":2,
  "attributes":{"code":"late","price_per_person":"100","guests_max":6,"duration_minutes":90}},
 {"slug":"tasting","name":"Tasting menu","status":"published","path":"/experiences/tasting","url":"https://example.com/experiences/tasting","sort_order":1,
  "attributes":{"code":"tasting","price_per_person":"85","summary":"Seven courses","guests_min":2,"guests_max":8,"duration_minutes":120,
  "price_options":[{"label":"Pairing","price":"65"}],"gallery":["/img/t.jpg"]}},
 {"slug":"no-code","name":"No code","status":"published","attributes":{}}
],"next_cursor":null}`

func expCardHost(t *testing.T, body string) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return body, nil }
	invalidateExps()
	t.Cleanup(invalidateExps)
	origNow := menuNow
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	menuNow = func() time.Time { return now }
	t.Cleanup(func() { menuNow = origNow })
	return h
}

func TestExpFuncsFields(t *testing.T) {
	expCardHost(t, experiencesJSON)
	gen, err := expCardsFunc(rawArgs("gen"))
	if err != nil || gen == "" {
		t.Fatalf("gen = %q, %v", gen, err)
	}
	if got, err := expCardsFunc(rawArgs(gen, "count")); got != "2" || err != nil {
		t.Fatalf("count = %q, %v; want 2 (an entry without a code is skipped)", got, err)
	}
	for _, c := range []struct {
		i     int
		field string
		want  string
	}{
		{0, "name", "Tasting menu"},
		{0, "code", "tasting"},
		{0, "price", "€65"},
		{0, "guests", "2 to 8 guests"},
		{0, "duration", "2 h"},
		{0, "summary", "Seven courses"},
		{0, "photo", "/img/t.jpg"},
		{0, "url", "https://example.com/experiences/tasting"},
		{0, "book_href", "/reserve?exp=tasting"},
		{0, "nope", ""},
		{1, "name", "Late supper"},
		{1, "price", "€100"},
		{1, "guests", "Up to 6 guests"},
		{1, "duration", "90 min"},
		{1, "photo", ""},
		{1, "url", "/experiences/late"},
		{2, "name", ""},
	} {
		got, err := expFunc(rawArgs(gen, c.i, c.field))
		if err != nil || got != c.want {
			t.Errorf("experience %d %s = %q, %v; want %q", c.i, c.field, got, err, c.want)
		}
	}
}

func TestExpFuncsUnknownGenFails(t *testing.T) {
	expCardHost(t, experiencesJSON)
	if got, err := expFunc(rawArgs("deadbeef", 0, "name")); got != "" || !errors.Is(err, errExpsChanged) {
		t.Errorf("experience with an unknown gen = %q, %v; want errExpsChanged", got, err)
	}
	if got, err := expCardsFunc(rawArgs("deadbeef", "count")); got != "" || !errors.Is(err, errExpsChanged) {
		t.Errorf("count with an unknown gen = %q, %v; want errExpsChanged", got, err)
	}
}

func TestExpFuncsEmptyAndHostError(t *testing.T) {
	expCardHost(t, `{"items":[],"next_cursor":null}`)
	gen, _ := expCardsFunc(rawArgs("gen"))
	if got, err := expCardsFunc(rawArgs(gen, "count")); got != "" || err != nil {
		t.Errorf("empty count = %q, %v; want empty success", got, err)
	}
	h := expCardHost(t, "")
	h.entities = func(string, map[string]any) (string, error) { return "", errors.New("unavailable") }
	if got, err := expCardsFunc(rawArgs("gen")); got != "" || err == nil {
		t.Errorf("gen on a host error = %q, %v; want an error", got, err)
	}
}

func TestExpCardsCap(t *testing.T) {
	var list []expCardView
	for i := 0; i < 30; i++ {
		list = append(list, expCardView{Code: "x", Name: "X"})
	}
	expCardHost(t, experiencesJSON)
	expLoader = func() ([]expCardView, error) { return list, nil }
	t.Cleanup(func() { expLoader = listExpCards })
	gen, _ := expCardsFunc(rawArgs("gen"))
	if got, _ := expCardsFunc(rawArgs(gen, "count")); got != "24" {
		t.Errorf("count = %q, want the cap 24", got)
	}
	if got, _ := expFunc(rawArgs(gen, 24, "name")); got != "" {
		t.Errorf("experience 24 = %q, want past the cap", got)
	}
}

// The experience and space snapshots are separate: a render that lists both
// keeps both tokens valid.
func TestExpAndSpaceSnapshotsIndependent(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(_ string, args map[string]any) (string, error) {
		if args["schema_slug"] == "space" {
			return spacesJSON, nil
		}
		return experiencesJSON, nil
	}
	invalidateExps()
	invalidateSpaces()
	t.Cleanup(invalidateExps)
	t.Cleanup(invalidateSpaces)
	eg, _ := expCardsFunc(rawArgs("gen"))
	sg, _ := spaceCardsFunc(rawArgs("gen"))
	if got, err := expFunc(rawArgs(eg, 0, "name")); got != "Tasting menu" || err != nil {
		t.Errorf("experience after a space gen = %q, %v", got, err)
	}
	if got, err := spaceFunc(rawArgs(sg, 0, "name")); got != "The Loft" || err != nil {
		t.Errorf("space after an experience gen = %q, %v", got, err)
	}
}
