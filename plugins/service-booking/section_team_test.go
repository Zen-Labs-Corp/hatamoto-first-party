package main

import (
	"strings"
	"testing"
)

func TestTeamGrid(t *testing.T) {
	h := withCatalog(t, nil, fixtureTeam())
	out := renderSection(t, "team_grid", nil)
	if strings.Count(out, `class="sbk-team__card"`) != 2 || strings.Index(out, ">Priya</a>") > strings.Index(out, ">Mia</a>") {
		t.Fatalf("cards: %s", out)
	}
	priya := out[strings.Index(out, `<li class="sbk-team__card">`):strings.Index(out, "</li>")]
	for _, want := range []string{
		`<img src="https://img.example/p.jpg"`, `<a href="/team/priya">Priya</a>`, `<p>Senior stylist</p>`,
		`<p>Colour, Curly cuts · In Tue to Sat</p>`, `href="/appointments?staff=team-priya"`, `>Book with Priya</a>`,
	} {
		if !strings.Contains(priya, want) {
			t.Errorf("Priya: missing %q in %s", want, priya)
		}
	}
	mia := out[strings.LastIndex(out, `<li class="sbk-team__card">`):]
	if strings.Contains(mia, "<img") || strings.Contains(mia, "<p>") {
		t.Errorf("Mia: %s", mia)
	}
	noHostCalls(t, h, out)
}

func TestTeamGridNotBookable(t *testing.T) {
	withCatalog(t, nil, fixtureTeam())
	out := renderSection(t, "team_grid", nil)
	if strings.Contains(out[strings.LastIndex(out, `<li class="sbk-team__card">`):], "sbk-book-btn") {
		t.Error("a person who is not bookable has a Book link")
	}
	if strings.Count(out, "sbk-book-btn") != 1 {
		t.Errorf("Book links: %s", out)
	}
}

func TestTeamGridTitle(t *testing.T) {
	withCatalog(t, nil, fixtureTeam())
	if out := renderSection(t, "team_grid", map[string]any{"title": "Meet the team"}); !strings.Contains(out, "<h2>Meet the team</h2>") {
		t.Errorf("title: %s", out)
	}
	if out := renderSection(t, "team_grid", nil); strings.Contains(out, "<h2>") {
		t.Errorf("no title: %s", out)
	}
}

func TestTeamGridEmpty(t *testing.T) {
	withCatalog(t, nil, nil)
	if out := renderSection(t, "team_grid", nil); strings.TrimSpace(out) != "" || strings.Contains(out, "<section") {
		t.Errorf("empty = %q", out)
	}
}

// A photo that slipped past safePhoto is still neutralised by the template.
func TestTeamGridPhotoEscaped(t *testing.T) {
	team := fixtureTeam()
	team[0].Photo = "javascript:alert(1)"
	withCatalog(t, nil, team)
	out := renderSection(t, "team_grid", nil)
	if strings.Contains(out, "javascript:") || !strings.Contains(out, "#ZgotmplZ") {
		t.Errorf("photo: %s", out)
	}
}

func TestTeamGridRowStaysConsistentAcrossSnapshots(t *testing.T) {
	priya := teamItem{ID: "team-priya", Path: "/team/priya", Name: "Priya", Role: "Senior stylist", Bookable: true}
	mia := teamItem{ID: "team-mia", Path: "/team/mia", Name: "Mia", Role: "Colourist"}
	withCatalog(t, nil, nil)
	out := renderWith(t, flipSnapshots(t, nil, nil, []teamItem{priya, mia}, []teamItem{mia, priya}), "team_grid")
	cards := strings.Split(out, `<li class="sbk-team__card">`)[1:]
	if len(cards) == 0 {
		t.Fatalf("no cards: %s", out)
	}
	for _, c := range cards {
		switch {
		case strings.Contains(c, ">Priya</a>"):
			if !strings.Contains(c, `href="/team/priya"`) || !strings.Contains(c, "Senior stylist") || !strings.Contains(c, "staff=team-priya") || strings.Contains(c, "Colourist") {
				t.Errorf("Priya card mixed: %s", c)
			}
		case strings.Contains(c, ">Mia</a>"):
			if !strings.Contains(c, `href="/team/mia"`) || !strings.Contains(c, "Colourist") || strings.Contains(c, "sbk-book-btn") {
				t.Errorf("Mia card mixed: %s", c)
			}
		default:
			t.Errorf("unknown card: %s", c)
		}
	}
}
