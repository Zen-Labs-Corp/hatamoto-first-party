package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func boardAt(t *testing.T, ts string) time.Time {
	t.Helper()
	n, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func menuEntry(slug, name string, items ...map[string]any) entry {
	list := make([]any, 0, len(items))
	for _, it := range items {
		list = append(list, it)
	}
	return entry{Slug: slug, Name: name, Status: "published", Attributes: map[string]any{"items": list}}
}

func testSettings() boardSettings {
	return boardSettings{List: "eu14", Currency: "EUR", Loc: time.UTC}
}

func TestBoardAllergenOrderAndWords(t *testing.T) {
	item := map[string]any{"name": "Dumplings", "allergens": []any{"sesame", "milk", "wheat", "bogus", "celery"}}
	e := menuEntry("lunch", "Lunch", item)
	eu := buildBoard([]entry{e}, testSettings(), time.Now())
	if got := eu.Menus[0].Sections[0].Items[0].Allergens; got != "Celery, Milk, Sesame, Wheat" {
		t.Errorf("eu14 allergens = %q", got)
	}
	us := testSettings()
	us.List = "us9"
	b := buildBoard([]entry{e}, us, time.Now())
	if got := b.Menus[0].Sections[0].Items[0].Allergens; got != "Milk, Wheat, Sesame, Celery" {
		t.Errorf("us9 allergens = %q", got)
	}
	if len(eu.Key) != 14 || len(b.Key) != 9 {
		t.Errorf("key lengths %d and %d, want 14 and 9", len(eu.Key), len(b.Key))
	}
}

func TestBoardDietsAndSoldOut(t *testing.T) {
	e := menuEntry("m", "M",
		map[string]any{"name": "Bowl", "diets": []any{"vegan", "gluten_free", "x"}, "sold_out": true},
		map[string]any{"name": "Milk shake", "diets": []any{"dairy_free"}})
	b := buildBoard([]entry{e}, testSettings(), time.Now())
	it := b.Menus[0].Sections[0].Items[0]
	if it.Diets != "Vegan · Gluten-free" {
		t.Errorf("diets = %q", it.Diets)
	}
	for _, c := range []string{"tb-d-vegan", "tb-d-vegetarian", "tb-d-gluten_free", "tb-is-soldout"} {
		if !strings.Contains(it.Classes, c) {
			t.Errorf("classes %q lack %s", it.Classes, c)
		}
	}
	if !it.SoldOut || !b.HasDiets {
		t.Errorf("soldOut %v hasDiets %v", it.SoldOut, b.HasDiets)
	}
	only := buildBoard([]entry{menuEntry("m", "M", map[string]any{"name": "Shake", "diets": []any{"dairy_free"}})}, testSettings(), time.Now())
	if only.HasDiets {
		t.Error("dairy_free alone must not switch the chips on")
	}
}

func TestBoardWineListHasNoChips(t *testing.T) {
	e := menuEntry("wine", "Wine", map[string]any{"name": "Rosso", "price": "7.50", "allergens": []any{"sulphites"}})
	b := buildBoard([]entry{e}, testSettings(), time.Now())
	it := b.Menus[0].Sections[0].Items[0]
	if b.HasDiets || it.Allergens != "Sulphites" || it.Price != "€7.50" {
		t.Errorf("hasDiets %v allergens %q price %q", b.HasDiets, it.Allergens, it.Price)
	}
}

func TestBoardDatedMenusAroundMidnight(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	s := testSettings()
	s.Loc = rome
	mk := func(day string) entry {
		e := menuEntry("d", "Daily", map[string]any{"name": "Soup"})
		e.Attributes["valid_on"] = day
		return e
	}
	// 23:30 UTC on the 17th is 00:30 on the 18th in Rome.
	now := boardAt(t, "2026-12-17T23:30:00Z")
	for day, want := range map[string]bool{"2026-12-17": false, "2026-12-18": true, "2026-12-19": false} {
		got := len(buildBoard([]entry{mk(day)}, s, now).Menus) == 1
		if got != want {
			t.Errorf("valid_on %s shown = %v, want %v", day, got, want)
		}
	}
	b := buildBoard([]entry{mk("2026-12-18")}, s, now)
	if b.Menus[0].When != "Menu for Fri 18 Dec" {
		t.Errorf("when = %q", b.Menus[0].When)
	}
	if got := buildBoard([]entry{menuEntry("u", "Undated")}, s, now); len(got.Menus) != 1 {
		t.Error("an undated menu must always show")
	}
}

func TestBoardUpdatedInVenueZone(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	s := testSettings()
	s.Loc = rome
	e := menuEntry("m", "M")
	e.UpdatedAt = "2026-12-18T15:40:00Z"
	if got := buildBoard([]entry{e}, s, time.Now()).Menus[0].Updated; got != "Fri 18 Dec, 16:40" {
		t.Errorf("updated = %q", got)
	}
}

func TestBoardMenuOrder(t *testing.T) {
	mk := func(slug, name string, order int, pub string) entry {
		e := menuEntry(slug, name)
		e.SortOrder, e.PublishedAt = order, pub
		return e
	}
	es := []entry{
		mk("late", "Late", 0, "2026-03-01T10:00:00Z"),
		mk("b", "B", 0, "2026-01-01T10:00:00Z"),
		mk("a", "A", 0, "2026-01-01T10:00:00Z"),
		mk("two", "Two", 2, "2026-09-01T10:00:00Z"),
		mk("one", "One", 1, "2026-09-02T10:00:00Z"),
	}
	var got []string
	for _, m := range buildBoard(es, testSettings(), time.Now()).Menus {
		got = append(got, m.Slug)
	}
	if want := "one two a b late"; strings.Join(got, " ") != want {
		t.Errorf("order = %v, want %s", got, want)
	}
}

func TestBoardCaps(t *testing.T) {
	var es []entry
	for i := range 15 {
		es = append(es, menuEntry(fmt.Sprintf("m%02d", i), fmt.Sprintf("M%02d", i)))
	}
	if n := len(buildBoard(es, testSettings(), time.Now()).Menus); n != maxMenus {
		t.Errorf("menus = %d, want %d", n, maxMenus)
	}
	var items []map[string]any
	for i := range 45 {
		items = append(items, map[string]any{"name": "x", "section": fmt.Sprintf("S%d", i)})
	}
	if n := len(buildBoard([]entry{menuEntry("m", "M", items...)}, testSettings(), time.Now()).Menus[0].Sections); n != maxSections {
		t.Errorf("sections = %d, want %d", n, maxSections)
	}
	items = nil
	for range 130 {
		items = append(items, map[string]any{"name": "x", "section": "One"})
	}
	if n := len(buildBoard([]entry{menuEntry("m", "M", items...)}, testSettings(), time.Now()).Menus[0].Sections[0].Items); n != maxItems {
		t.Errorf("items = %d, want %d", n, maxItems)
	}
}

func TestBoardSections(t *testing.T) {
	e := menuEntry("m", "M",
		map[string]any{"name": "a"},
		map[string]any{"name": "b", "section": " Starters "},
		map[string]any{"name": "c", "section": "Mains"},
		map[string]any{"name": "d", "section": "Starters"},
		map[string]any{"name": "e"},
		map[string]any{"name": ""},
		map[string]any{"name": "f"})
	var got []string
	for _, s := range buildBoard([]entry{e}, testSettings(), time.Now()).Menus[0].Sections {
		var names []string
		for _, it := range s.Items {
			names = append(names, it.Name)
		}
		got = append(got, s.Name+":"+strings.Join(names, ","))
	}
	if want := ":a|Starters:b,d|Mains:c|:e,f"; strings.Join(got, "|") != want {
		t.Errorf("sections = %v, want %s", got, want)
	}
}

func TestBoardPrices(t *testing.T) {
	cases := []struct{ cur, price, want, raw string }{
		{"EUR", "12", "€12", "12"},
		{"EUR", "12.50", "€12.50", "12.50"},
		{"EUR", "12.00", "€12", "12.00"},
		{"GBP", "3", "£3", "3"},
		{"USD", "4.25", "$4.25", "4.25"},
		{"CHF", "12", "CHF 12", "12"},
		{"EUR", "12.5", "", ""},
		{"EUR", "-3", "", ""},
		{"EUR", "free", "", ""},
	}
	for _, c := range cases {
		s := testSettings()
		s.Currency = c.cur
		b := buildBoard([]entry{menuEntry("m", "M", map[string]any{"name": "x", "price": c.price})}, s, time.Now())
		it := b.Menus[0].Sections[0].Items[0]
		if it.Price != c.want || it.PriceRaw != c.raw {
			t.Errorf("%s %q: price %q raw %q, want %q %q", c.cur, c.price, it.Price, it.PriceRaw, c.want, c.raw)
		}
	}
}

func TestBoardTolerantAttributes(t *testing.T) {
	e := entry{Slug: "m", Name: "M", Status: "published", Attributes: map[string]any{
		"items":  []any{"junk", 3, map[string]any{"name": 5}, map[string]any{"name": "ok", "diets": "vegan", "allergens": []any{1, nil}, "price": 12, "sold_out": "yes", "photo": "javascript:x"}},
		"served": 4, "valid_on": "not a date",
	}}
	b := buildBoard([]entry{e, {Slug: "n", Name: "N", Status: "published"}}, testSettings(), time.Now())
	if len(b.Menus) != 2 || len(b.Menus[0].Sections) != 1 || b.Menus[0].Sections[0].Items[0].Name != "ok" {
		t.Fatalf("board = %+v", b)
	}
	it := b.Menus[0].Sections[0].Items[0]
	if it.Diets != "" || it.Allergens != "" || it.Price != "" || it.SoldOut || it.Photo != "" {
		t.Errorf("item = %+v", it)
	}
}

func TestBoardNoticeAndChecked(t *testing.T) {
	b := buildBoard(nil, testSettings(), time.Now())
	if b.Notice != defaultNotice || b.Checked != "" {
		t.Errorf("notice %q checked %q", b.Notice, b.Checked)
	}
	s := testSettings()
	s.Notice, s.CheckedOn = "Ask staff.", "2026-12-18"
	b = buildBoard(nil, s, time.Now())
	if b.Notice != "Ask staff." || b.Checked != "18 Dec 2026" {
		t.Errorf("notice %q checked %q", b.Notice, b.Checked)
	}
	s.CheckedOn = "soon"
	if got := buildBoard(nil, s, time.Now()).Checked; got != "" {
		t.Errorf("checked = %q for a bad date", got)
	}
}

func TestBoardSettings(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"allergen_list":"us9","allergen_notice":" Hi ","allergen_checked_on":"2026-12-18","currency":"GBP","timezone":"Europe/Rome"}`
	s := readBoardSettings()
	if s.List != "us9" || s.Notice != "Hi" || s.CheckedOn != "2026-12-18" || s.Currency != "GBP" || s.Loc.String() != "Europe/Rome" {
		t.Errorf("settings = %+v", s)
	}
	h.settings = `{"allergen_list":"x","allergen_checked_on":"bad","currency":"eur","timezone":"Nowhere/Land"}`
	s = readBoardSettings()
	if s.List != "eu14" || s.CheckedOn != "" || s.Currency != "EUR" || s.Loc != time.UTC {
		t.Errorf("bad settings gave %+v, want the defaults", s)
	}
}

func TestBoardSettingsHostErrorGivesDefaults(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `not json`
	s := readBoardSettings()
	if s.List != "eu14" || s.Currency != "EUR" || s.Loc != time.UTC {
		t.Errorf("settings = %+v", s)
	}
}

func TestMenuListEntriesPagesAndErrors(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["schema_slug"] != "menu" || args["status"] != "published" || args["limit"] != listLimit {
			t.Errorf("args = %v", args)
		}
		if args["cursor"] == nil {
			return `{"items":[{"slug":"a","name":"A"}],"next_cursor":"c1"}`, nil
		}
		return `{"items":[{"slug":"b","name":"B"}],"next_cursor":null}`, nil
	}
	es, err := listEntries(menuSchema)
	if err != nil || len(es) != 2 || es[1].Slug != "b" || len(h.entityCalls) != 2 {
		t.Fatalf("entries %v err %v calls %d", es, err, len(h.entityCalls))
	}
	h.entities = nil
	if _, err := loadBoard(); err == nil {
		t.Error("a host error must be an error")
	}
}

func TestMenuLoadBoard(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"USD"}`
	h.entities = func(string, map[string]any) (string, error) {
		raw, _ := json.Marshal(map[string]any{"items": []any{map[string]any{
			"slug": "lunch", "name": "Lunch", "status": "published",
			"attributes": map[string]any{"items": []any{map[string]any{"name": "Soup", "price": "5"}}},
		}}})
		return string(raw), nil
	}
	b, err := loadBoard()
	if err != nil || len(b.Menus) != 1 || b.Menus[0].Sections[0].Items[0].Price != "$5" {
		t.Errorf("board %+v err %v", b, err)
	}
}

// Many pages: the read stops at the cap with what it has, newest first, and
// the board still loads.
func TestMenuListEntriesStopsAtTheCap(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.entities = func(_ string, args map[string]any) (string, error) {
		var items []string
		for range args["limit"].(int) {
			n++
			items = append(items, fmt.Sprintf(`{"slug":"m%d","name":"M%d"}`, n, n))
		}
		return `{"items":[` + strings.Join(items, ",") + `],"next_cursor":"more"}`, nil
	}
	es, err := listEntries(menuSchema)
	if err != nil || len(es) != maxListItems || es[0].Slug != "m1" {
		t.Fatalf("got %d entries, err %v; want %d and no error", len(es), err, maxListItems)
	}
	if len(h.logs) == 0 {
		t.Error("reaching the cap must be logged")
	}
	if _, err := loadBoard(); err != nil {
		t.Errorf("loadBoard past the cap: %v", err)
	}
}

// A page over core's 2 MiB cap is refused with invalid_argument; the read
// asks again with a smaller limit.
func TestMenuListEntriesHalvesTheLimitWhenRefused(t *testing.T) {
	h := newFakeHost(t)
	var limits []int
	h.entities = func(_ string, args map[string]any) (string, error) {
		l := args["limit"].(int)
		limits = append(limits, l)
		if l > 6 {
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "result too large"}
		}
		return `{"items":[{"slug":"a","name":"A"}],"next_cursor":null}`, nil
	}
	es, err := listEntries(menuSchema)
	if err != nil || len(es) != 1 {
		t.Fatalf("entries %v err %v", es, err)
	}
	if fmt.Sprint(limits) != "[25 12 6]" {
		t.Errorf("limits = %v, want [25 12 6]", limits)
	}
	h.entities = func(string, map[string]any) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "nope"}
	}
	if _, err := listEntries(menuSchema); err == nil {
		t.Error("a refusal at limit 1 must be an error")
	}
}
