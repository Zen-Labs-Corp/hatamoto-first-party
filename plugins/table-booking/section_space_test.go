package main

import (
	"strings"
	"testing"
)

func TestSectionEnquireButton(t *testing.T) {
	out := markup(renderSection(t, "tb_enquire_button", nil))
	if !strings.Contains(out, `href="/enquire"`) || !strings.Contains(out, ">Ask about a date<") {
		t.Errorf("default button = %q", out)
	}
	out = markup(renderSection(t, "tb_enquire_button", map[string]any{"space": "the-cellar", "label": "Enquire"}))
	if !strings.Contains(out, `href="/enquire?space=the-cellar"`) || !strings.Contains(out, ">Enquire<") {
		t.Errorf("space button = %q", out)
	}
}

func TestSectionEnquireButtonEscapesSpace(t *testing.T) {
	out := renderSection(t, "tb_enquire_button", map[string]any{"space": `"><script>x</script>`})
	if strings.Contains(out, "<script") || strings.Contains(out, `"><`) {
		t.Errorf("space value not escaped: %q", out)
	}
}

func TestSectionSpaceCards(t *testing.T) {
	h := spaceHost(t, spacesJSON)
	out := renderSection(t, "space_cards", map[string]any{"heading": "Private spaces"})
	m := markup(out)
	if n := strings.Count(m, `<li class="tb-space">`); n != 2 {
		t.Fatalf("%d cards, want 2: %s", n, m)
	}
	for _, want := range []string{
		"<h2>Private spaces</h2>", ">The Cellar</a>", "Seated 14", "Standing 20", "Minimum spend €700", "Vaulted room",
		`href="/enquire?space=the-cellar"`, `href="/enquire?space=the-loft"`, `src="/img/cellar.jpg"`, ">The Loft</a>", "Seated 8",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("cards lack %q", want)
		}
	}
	if strings.Contains(m, "Standing 0") || strings.Contains(m, "Standing </span>") {
		t.Error("an empty standing count was printed")
	}
	if strings.Contains(out, "<script") {
		t.Error("render printed a script")
	}
	if len(h.calls) != 0 {
		t.Errorf("render made %d db calls", len(h.calls))
	}
}

func TestSectionSpaceCardsEmpty(t *testing.T) {
	spaceHost(t, `{"items":[],"next_cursor":null}`)
	if out := strings.TrimSpace(renderSection(t, "space_cards", nil)); out != "" {
		t.Errorf("no spaces printed %q", out)
	}
}
