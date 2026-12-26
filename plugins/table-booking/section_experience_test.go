package main

import (
	"strings"
	"testing"
)

func TestSectionExperienceCardsSeveral(t *testing.T) {
	h := expCardHost(t, experiencesJSON)
	out := renderSection(t, "experience_cards", map[string]any{"heading": "Experiences"})
	m := markup(out)
	if n := strings.Count(m, `<li class="tb-exp">`); n != 2 {
		t.Fatalf("%d cards, want 2: %s", n, m)
	}
	for _, want := range []string{
		"<h2>Experiences</h2>", `<a href="https://example.com/experiences/tasting">Tasting menu</a>`, `<a href="/experiences/late">Late supper</a>`,
		"Seven courses", "2 to 8 guests", "2 h", "Up to 6 guests", "90 min", `src="/img/t.jpg"`,
		"From €65 per guest", "From €100 per guest",
		`class="tb-book-btn" href="/reserve?exp=tasting"`, `class="tb-book-btn" href="/reserve?exp=late"`,
	} {
		if !strings.Contains(m, want) {
			t.Errorf("cards lack %q: %s", want, m)
		}
	}
	if strings.Count(m, "<img") != 1 {
		t.Errorf("want one photo, got: %s", m)
	}
	if strings.Contains(out, "<script") {
		t.Error("render printed a script")
	}
	if len(h.calls) != 0 {
		t.Errorf("render made %d db calls", len(h.calls))
	}
}

func TestSectionExperienceCardsOne(t *testing.T) {
	expCardHost(t, `{"items":[{"slug":"solo","name":"Solo","status":"published","attributes":{"code":"solo","price_per_person":"40"}}],"next_cursor":null}`)
	m := markup(renderSection(t, "experience_cards", nil))
	if strings.Count(m, `<li class="tb-exp">`) != 1 || !strings.Contains(m, "From €40 per guest") || !strings.Contains(m, `href="/reserve?exp=solo"`) {
		t.Errorf("one card = %s", m)
	}
	if strings.Contains(m, "<h2>") || strings.Contains(m, "<img") || strings.Contains(m, "tb-exp__facts") || strings.Contains(m, "<a href=\"\"") {
		t.Errorf("empty parts were printed: %s", m)
	}
}

func TestSectionExperienceCardsLowestOption(t *testing.T) {
	expCardHost(t, `{"items":[{"slug":"x","name":"X","status":"published","attributes":{"code":"x","price_per_person":"100",
	 "price_options":[{"label":"A","price":"65"},{"label":"B","price":"30.50"}]}}],"next_cursor":null}`)
	if m := markup(renderSection(t, "experience_cards", nil)); !strings.Contains(m, "From €30.50 per guest") {
		t.Errorf("lowest price missing: %s", m)
	}
}

func TestSectionExperienceCardsNoPhoto(t *testing.T) {
	expCardHost(t, `{"items":[{"slug":"x","name":"X","status":"published","attributes":{"code":"x","price_per_person":"40","gallery":["javascript:alert(1)"]}}],"next_cursor":null}`)
	m := markup(renderSection(t, "experience_cards", nil))
	if strings.Contains(m, "<img") || !strings.Contains(m, "From €40 per guest") || !strings.Contains(m, `href="/reserve?exp=x"`) {
		t.Errorf("card = %s", m)
	}
}

func TestSectionExperienceCardsEmpty(t *testing.T) {
	expCardHost(t, `{"items":[],"next_cursor":null}`)
	if out := strings.TrimSpace(renderSection(t, "experience_cards", nil)); out != "" {
		t.Errorf("no experiences printed %q", out)
	}
	expCardHost(t, `{"items":[{"slug":"x","name":"X","status":"published","attributes":{}}],"next_cursor":null}`)
	if out := strings.TrimSpace(renderSection(t, "experience_cards", nil)); out != "" {
		t.Errorf("no valid experience printed %q", out)
	}
}

func TestSectionExperienceCardsSkipsUnbookable(t *testing.T) {
	expCardHost(t, `{"items":[{"slug":"x","name":"X","status":"published","attributes":{"code":"x","price_per_person":"abc","price_options":[{"label":"A","price":"38"}]}}],"next_cursor":null}`)
	if out := strings.TrimSpace(renderSection(t, "experience_cards", nil)); out != "" {
		t.Errorf("entry with an invalid base price printed %q", out)
	}
}
