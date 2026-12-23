package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestDurationText(t *testing.T) {
	for min, want := range map[int]string{45: "45 min", 60: "1 h", 90: "1 h 30", 125: "2 h 05", 150: "2 h 30", 0: "", -5: ""} {
		if got := durationText(min); got != want {
			t.Errorf("durationText(%d) = %q, want %q", min, got, want)
		}
	}
}

// svc builds a service entry; order < 0 leaves the attribute out.
func svc(id, name, cat string, order int, published string) entry {
	a := map[string]any{}
	if cat != "" {
		a["category"] = cat
	}
	if order >= 0 {
		a["order"] = float64(order)
	}
	return entry{ID: id, Slug: id, Name: name, Status: "published", Path: "/services/" + id, PublishedAt: published, Attributes: a}
}

func names(items []menuItem) string {
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return strings.Join(out, ",")
}

func TestBuildMenuOrderAndGroups(t *testing.T) {
	draft := svc("d", "Draft", "Cuts", 0, "")
	draft.Status = "draft"
	es := []entry{
		svc("skin", "Skin", "Cuts", 5, ""),
		svc("consult", "Consultation", "", 6, ""),
		svc("noorder", "NoOrder", "Cuts", -1, ""),
		svc("gloss", "Gloss", "Colour", 4, ""),
		draft,
		svc("full", "Full", "Colour", 3, ""),
		svc("cut", "Cut", "Cuts", 2, ""),
		svc("root", "Root", "Colour", 1, ""),
	}
	got := buildMenu(es, nil, nil, "EUR")
	if want := "Root,Full,Gloss,Cut,Skin,NoOrder,Consultation"; names(got) != want {
		t.Errorf("order = %s, want %s", names(got), want)
	}
	if got[len(got)-1].Category != "" || got[0].Category != "Colour" || got[3].Category != "Cuts" {
		t.Errorf("categories = %+v", got)
	}
}

func TestBuildMenuTieBreak(t *testing.T) {
	es := []entry{
		svc("b", "B", "", 1, "2026-01-01T10:00:00Z"),
		svc("a", "A", "", 1, "2026-01-01T10:00:00Z"),
		svc("new", "New", "", 1, "2026-02-01T10:00:00Z"),
		svc("nodate", "NoDate", "", 1, ""),
	}
	if got, want := names(buildMenu(es, nil, nil, "EUR")), "New,A,B,NoDate"; got != want {
		t.Errorf("order = %s, want %s", got, want)
	}
}

func cents(c int64) *int64 { return &c }

func TestBuildMenuText(t *testing.T) {
	root := svc("root", "Root", "", 1, "")
	root.Attributes["duration_minutes"] = float64(90)
	root.Attributes["price_note"] = "  patch test needed "
	cut := svc("cut", "Cut", "", 2, "")
	cut.Attributes["price_to"] = float64(64)
	bare := svc("bare", "Bare", "", 3, "")
	bare.Attributes["price_from"] = float64(38)
	facts := map[string]priceFacts{
		"root": {Active: true, Bookable: true, From: cents(6800), Lo: cents(6800), Hi: cents(7500)},
		"cut":  {Active: true, Bookable: true, From: cents(5200), Lo: cents(5200), Hi: cents(5200)},
	}
	staff := map[string][]staffRef{
		"cut": {{Name: "Priya", Role: "Stylist"}, {Name: "Mia", Role: "Senior stylist"}},
	}
	got := buildMenu([]entry{root, cut, bare}, facts, staff, "EUR")
	r, c, b := got[0], got[1], got[2]
	if r.Price != "from 68" || r.Time != "1 h 30" || r.Meta != "patch test needed" || !r.Bookable || r.Path != "/services/root" {
		t.Errorf("root = %+v", r)
	}
	if c.Price != "52 to 64" || c.Meta != "Stylist or Senior stylist" {
		t.Errorf("cut = %+v", c)
	}
	if b.Price != "38" || b.Bookable || b.Meta != "" || b.Time != "" {
		t.Errorf("bare = %+v", b)
	}
	root.Attributes["price_note"] = "note"
	staff["root"] = []staffRef{{Name: "Priya", Role: "Stylist"}}
	if m := buildMenu([]entry{root}, facts, staff, "EUR")[0].Meta; m != "Stylist · note" {
		t.Errorf("both = %q", m)
	}
	facts["root"] = priceFacts{Active: true, Bookable: false, From: cents(6800), Lo: cents(6800), Hi: cents(6800)}
	if it := buildMenu([]entry{root}, facts, nil, "EUR")[0]; it.Bookable {
		t.Errorf("not bookable online: %+v", it)
	}
}

func TestBuildTeam(t *testing.T) {
	mk := func(id, name string, order int, attrs map[string]any) entry {
		attrs["order"] = float64(order)
		return entry{ID: id, Slug: id, Name: name, Status: "published", Path: "/team/" + id, Attributes: attrs}
	}
	priya := mk("p", "Priya", 1, map[string]any{
		"role": " Senior stylist ", "specialities": []any{"Colour", "Curly cuts", 3, ""},
		"days_in": "Tue to Sat", "photo": "https://img.example/p.jpg",
	})
	priya.Attributes["offers_video"] = true
	mia := mk("m", "Mia", 2, map[string]any{"photo": "/media/p.jpg"})
	draft := mk("d", "Draft", 0, map[string]any{})
	draft.Status = "draft"
	got := buildTeam([]entry{mia, draft, priya}, map[string]bool{"p": true})
	if len(got) != 2 || got[0].Name != "Priya" || got[1].Name != "Mia" {
		t.Fatalf("team = %+v", got)
	}
	p := got[0]
	if p.Role != "Senior stylist" || p.Specs != "Colour, Curly cuts" || p.Days != "Tue to Sat" || !p.Bookable || p.Path != "/team/p" {
		t.Errorf("priya = %+v", p)
	}
	if !p.Video || got[1].Video {
		t.Errorf("offers_video: priya %v, mia %v, want true and false", p.Video, got[1].Video)
	}
	if got[1].Bookable || got[1].Photo != "/media/p.jpg" {
		t.Errorf("mia = %+v", got[1])
	}
	for in, want := range map[any]string{
		"https://img.example/p.jpg": "https://img.example/p.jpg", "/media/p.jpg": "/media/p.jpg",
		"javascript:alert(1)": "", "//evil.example/x": "", "data:x": "", 7: "", nil: "",
	} {
		if got := safePhoto(in); got != want {
			t.Errorf("safePhoto(%v) = %q, want %q", in, got, want)
		}
	}
}

// catalogHost answers a service and a team list and every db.query with the
// matching cell, and counts the host calls by kind.
type catalogHost struct {
	*fakeHost
	settingsCalls int
	fail          bool
}

func newCatalogHost(t *testing.T) *catalogHost {
	h := &catalogHost{fakeHost: newFakeHost(t)}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			h.settingsCalls++
		}
		return inner(fn, args, out)
	}
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == serviceSchema {
			return `{"items":[{"id":"cut","slug":"cut","name":"Cut","status":"published","attributes":{"order":1}}],"next_cursor":null}`, nil
		}
		return `{"items":[{"id":"p","slug":"p","name":"Priya","status":"published","attributes":{}}],"next_cursor":null}`, nil
	}
	h.answer = func(c call) (string, error) {
		if h.fail {
			return "", errors.New("db down")
		}
		switch {
		case c.sql == allPriceFactsSQL:
			return `{"cut":{"active":true,"bookable":true,"from":5200,"lo":5200,"hi":5200}}`, nil
		case c.sql == allStaffLinesSQL:
			return `{}`, nil
		}
		return `["p"]`, nil
	}
	return h
}

func hostCalls(h *catalogHost) int { return len(h.calls) + len(h.entityCalls) + h.settingsCalls }

func moveClock(t *testing.T, d time.Duration) {
	t.Helper()
	orig := catalogNow
	t.Cleanup(func() { catalogNow = orig })
	base := orig()
	catalogNow = func() time.Time { return base.Add(d) }
}

func TestCurrentMenuCaches(t *testing.T) {
	t.Cleanup(invalidateCatalog)
	invalidateCatalog()
	h := newCatalogHost(t)
	if got := currentMenu(); len(got) != 1 || got[0].Price != "52" || !got[0].Bookable {
		t.Fatalf("menu = %+v", got)
	}
	if len(h.entityCalls) != 1 || len(h.calls) != 2 || h.settingsCalls != 1 {
		t.Fatalf("first build: entities %d db %d settings %d", len(h.entityCalls), len(h.calls), h.settingsCalls)
	}
	before := hostCalls(h)
	currentMenu()
	if hostCalls(h) != before {
		t.Errorf("a fresh snapshot made %d host calls", hostCalls(h)-before)
	}
	invalidateCatalog()
	currentMenu()
	if hostCalls(h) == before {
		t.Error("invalidate did not rebuild")
	}
	before = hostCalls(h)
	moveClock(t, catalogTTL+time.Second)
	currentMenu()
	if hostCalls(h) == before {
		t.Error("an expired snapshot was not rebuilt")
	}
	invalidateCatalog()
	h.fail = true
	before = hostCalls(h)
	if got := currentMenu(); got != nil {
		t.Errorf("db error = %+v", got)
	}
	h.fail = false
	mid := hostCalls(h)
	if got := currentMenu(); len(got) != 1 || hostCalls(h) == mid || mid == before {
		t.Errorf("error was cached: %+v", got)
	}
}

func TestCurrentTeamCaches(t *testing.T) {
	t.Cleanup(invalidateCatalog)
	invalidateCatalog()
	h := newCatalogHost(t)
	got := currentTeam()
	if len(got) != 1 || !got[0].Bookable || len(h.entityCalls) != 1 || len(h.calls) != 1 || h.settingsCalls != 0 {
		t.Fatalf("team = %+v, entities %d db %d", got, len(h.entityCalls), len(h.calls))
	}
	before := hostCalls(h)
	currentTeam()
	if hostCalls(h) != before {
		t.Error("a fresh snapshot made host calls")
	}
	moveClock(t, catalogTTL+time.Second)
	currentTeam()
	if hostCalls(h) == before {
		t.Error("an expired snapshot was not rebuilt")
	}
	invalidateCatalog()
	h.fail = true
	if got := currentTeam(); got != nil {
		t.Errorf("db error = %+v", got)
	}
	h.fail = false
	if got := currentTeam(); len(got) != 1 {
		t.Errorf("error was cached: %+v", got)
	}
}

func TestCatalogSQLGuard(t *testing.T) {
	for _, s := range []string{allPriceFactsSQL, allStaffLinesSQL, bookableStaffSQL} {
		assertGuardWords(t, s)
	}
}

func TestEntryHooksInvalidateCatalog(t *testing.T) {
	newFakeHost(t)
	t.Cleanup(invalidateCatalog)
	prime := func() { menuOK, teamOK = true, true }
	for _, schema := range []string{serviceSchema, staffSchema} {
		prime()
		fire(t, sdk.EntityUpdated, schema, "x")
		if menuOK || teamOK {
			t.Errorf("update of %s kept the snapshot", schema)
		}
		prime()
		fire(t, sdk.EntityDeleted, schema, "x")
		if menuOK || teamOK {
			t.Errorf("delete of %s kept the snapshot", schema)
		}
	}
	prime()
	fire(t, sdk.EntityUpdated, "page", "x")
	fire(t, sdk.EntityDeleted, "page", "x")
	if !menuOK || !teamOK {
		t.Error("another schema dropped the snapshot")
	}
}
