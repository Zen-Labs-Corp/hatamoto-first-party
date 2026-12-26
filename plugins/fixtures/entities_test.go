package main

import (
	"encoding/json"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestMatchSlug(t *testing.T) {
	london := mustLoc(t, "Europe/London")
	paris := mustLoc(t, "Europe/Paris")
	m := matchView{HomeName: "A.F.C. Hollow", AwayName: "Øster", Kickoff: time.Date(2026, 12, 13, 15, 0, 0, 0, london)}
	if got, want := matchSlug(m, london), "a-f-c-hollow-v-ster-2026-12-13"; got != want {
		t.Fatalf("slug = %q, want %q", got, want)
	}
	late := matchView{HomeName: "A", AwayName: "!!!", Kickoff: time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)}
	if got, want := matchSlug(late, paris), "a-v-side-2027-01-01"; got != want {
		t.Fatalf("slug = %q, want %q", got, want)
	}
	long := matchView{HomeName: "x x x x x x x x x x x x x x x x x x x x x x x x", AwayName: "B", Kickoff: late.Kickoff}
	if got := slugPart(long.HomeName, 40); len(got) > 40 || got[len(got)-1] == '-' {
		t.Fatalf("slugPart = %q", got)
	}
	if matchName(m) != "A.F.C. Hollow v Øster" {
		t.Fatal("matchName")
	}
}

func TestMatchAttributes(t *testing.T) {
	loc := mustLoc(t, "Europe/London")
	m := matchView{
		Kickoff: time.Date(2026, 12, 13, 14, 0, 0, 0, loc), Competition: "League", Round: 3,
		HomeName: "Home", AwayName: "Away", HomeTeam: "home-team",
	}
	got, err := matchAttributes(m, loc, false)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"away_name":"Away","competition":"League","home_name":"Home","home_team":"home-team","kickoff":"2026-12-13T14:00:00Z","match_state":"scheduled","round":3}`
	if string(got) != want {
		t.Fatalf("create attrs\n got %s\nwant %s", got, want)
	}
	m.Venue, m.VenueText, m.Competition = "", "", ""
	got, _ = matchAttributes(m, loc, true)
	var back map[string]any
	if err := json.Unmarshal(got, &back); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"venue", "venue_text", "competition", "division", "away_team", "state_reason"} {
		if v, ok := back[k]; !ok || v != nil {
			t.Fatalf("update key %s = %v (present %v), want null", k, v, ok)
		}
	}
	if back["round"] != float64(3) || back["home_team"] != "home-team" {
		t.Fatalf("update attrs %v", back)
	}
	if _, ok := back["report"]; ok {
		t.Fatal("the report link is never sent")
	}
	for _, k := range []string{"home_score", "away_score", "score_text"} {
		if v, ok := back[k]; !ok || v != nil {
			t.Fatalf("update key %s = %v (present %v), want null", k, v, ok)
		}
	}
}

func TestMatchAttributesScored(t *testing.T) {
	loc := mustLoc(t, "UTC")
	h, a := 3, 0
	m := matchView{Kickoff: time.Date(2026, 12, 13, 14, 0, 0, 0, loc), HomeName: "Home FC", AwayName: "Away Town", State: "played", HomeScore: &h, AwayScore: &a, ScoreText: "3-0 (walkover)"}
	got, err := matchAttributes(m, loc, false)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(got, &back); err != nil {
		t.Fatal(err)
	}
	if back["home_score"] != float64(3) || back["away_score"] != float64(0) || back["score_text"] != "3-0 (walkover)" {
		t.Fatalf("scored attrs %v", back)
	}
}

func TestHostEntities(t *testing.T) {
	calls := fakeHost(func(fn, _ string, out any) error {
		switch fn {
		case sdk.FnEntitiesCreate:
			return json.Unmarshal([]byte(`{"id":"e1","slug":"s-2"}`), out)
		case sdk.FnEntitiesDelete, sdk.FnEntitiesGet:
			return &sdk.HostError{Code: sdk.ErrNotFound}
		}
		return nil
	})
	var h hostEntities
	ref, err := h.create("A v B", "s", json.RawMessage(`{"k":1}`))
	if err != nil || ref.ID != "e1" || ref.Slug != "s-2" {
		t.Fatalf("create = %v, %v", ref, err)
	}
	if err := h.update("e1", "A v B", json.RawMessage(`{"k":null}`)); err != nil {
		t.Fatal(err)
	}
	if err := h.remove("e1"); err != nil {
		t.Fatalf("remove not_found = %v, want nil", err)
	}
	if _, ok, err := h.bySlug("s"); ok || err != nil {
		t.Fatalf("bySlug = %v, %v", ok, err)
	}
	c := *calls
	if c[0].args["status"] != "published" || c[0].args["slug"] != "s" {
		t.Fatalf("create args %v", c[0].args)
	}
	if _, has := c[1].args["status"]; has || c[1].args["id"] != "e1" {
		t.Fatalf("update args %v", c[1].args)
	}
	g := c[3].args
	if p, has := g["parent_id"]; !has || p != nil || g["schema_slug"] != "match" || g["slug"] != "s" {
		t.Fatalf("get args %v", g)
	}
}
