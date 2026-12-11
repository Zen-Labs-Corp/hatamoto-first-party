package main

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func rawArgs(vs ...any) []json.RawMessage {
	out := make([]json.RawMessage, len(vs))
	for i, v := range vs {
		out[i], _ = json.Marshal(v)
	}
	return out
}

// primeBoard installs a snapshot that never expires during the test.
func primeBoard(t *testing.T, b boardView) {
	t.Helper()
	origNow := menuNow
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	menuNow = func() time.Time { return now }
	setBoard(b)
	t.Cleanup(func() { menuNow = origNow; invalidateBoard() })
}

func snapFixture() boardView {
	return buildBoard([]entry{
		{Slug: "lunch", Name: "Lunch", Status: "published", Path: "/menu/lunch", URL: "https://example.com/menu/lunch",
			UpdatedAt: "2026-12-18T15:40:00Z",
			Attributes: map[string]any{"served": "Tue to Sat", "notes": "Cash free", "items": []any{
				map[string]any{"name": "Soup", "description": "Leek", "price": "5.50", "section": "Starters", "diets": []any{"vegan"}, "allergens": []any{"celery"}, "photo": "/a.jpg"},
				map[string]any{"name": "Stew", "section": "Starters", "sold_out": true},
			}}},
		{Slug: "wine", Name: "Wine", Status: "published", Path: "/menu/wine"},
	}, boardSettings{List: "eu14", Currency: "EUR", Loc: time.UTC, Notice: "Ask us.", CheckedOn: "2026-12-18"}, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
}

func TestFuncsFromSnapshotMakeNoHostCalls(t *testing.T) {
	h := newFakeHost(t)
	primeBoard(t, snapFixture())
	cases := []struct {
		name string
		got  func() (string, error)
		want string
	}{
		{"count", func() (string, error) { return boardFunc(rawArgs(boardGen, "count")) }, "2"},
		{"has_diets", func() (string, error) { return boardFunc(rawArgs(boardGen, "has_diets")) }, "1"},
		{"notice", func() (string, error) { return boardFunc(rawArgs(boardGen, "notice")) }, "Ask us."},
		{"checked", func() (string, error) { return boardFunc(rawArgs(boardGen, "checked")) }, "18 Dec 2026"},
		{"unknown board field", func() (string, error) { return boardFunc(rawArgs(boardGen, "nope")) }, ""},
		{"slug", func() (string, error) { return indexed(menuFunc)(rawArgs(boardGen, 0, "slug")) }, "lunch"},
		{"name", func() (string, error) { return indexed(menuFunc)(rawArgs(boardGen, 1, "name")) }, "Wine"},
		{"served", func() (string, error) { return indexed(menuFunc)(rawArgs(boardGen, 0, "served")) }, "Tue to Sat"},
		{"notes", func() (string, error) { return indexed(menuFunc)(rawArgs(boardGen, 0, "notes")) }, "Cash free"},
		{"updated", func() (string, error) { return indexed(menuFunc)(rawArgs(boardGen, 0, "updated")) }, "Fri 18 Dec, 15:40"},
		{"url", func() (string, error) { return indexed(menuFunc)(rawArgs(boardGen, 0, "url")) }, "https://example.com/menu/lunch"},
		{"url falls back to path", func() (string, error) { return indexed(menuFunc)(rawArgs(boardGen, 1, "url")) }, "/menu/wine"},
		{"menu past the end", func() (string, error) { return indexed(menuFunc)(rawArgs(boardGen, 2, "slug")) }, ""},
		{"section name", func() (string, error) { return indexed(sectionFunc)(rawArgs(boardGen, 0, 0, "name")) }, "Starters"},
		{"section items", func() (string, error) { return indexed(sectionFunc)(rawArgs(boardGen, 0, 0, "items")) }, "2"},
		{"section past the end", func() (string, error) { return indexed(sectionFunc)(rawArgs(boardGen, 0, 1, "name")) }, ""},
		{"item name", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 0, "name")) }, "Soup"},
		{"item description", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 0, "description")) }, "Leek"},
		{"item price", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 0, "price")) }, "€5.50"},
		{"item photo", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 0, "photo")) }, "/a.jpg"},
		{"item classes", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 0, "classes")) }, "tb-d-vegan tb-d-vegetarian"},
		{"item diets", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 0, "diets")) }, "Vegan"},
		{"item allergens", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 0, "allergens")) }, "Celery"},
		{"sold out", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 1, "sold_out")) }, "Sold out"},
		{"not sold out", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 0, "sold_out")) }, ""},
		{"item past the end", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, 2, "name")) }, ""},
		{"flat item name", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 1, "name")) }, "Stew"},
		{"flat item opens a section", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, "opens")) }, "1"},
		{"flat item inside a section", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 1, "opens")) }, ""},
		{"flat section name on the first item", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 0, "section")) }, "Starters"},
		{"flat section name only there", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 1, "section")) }, ""},
		{"flat item sold out", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 1, "sold_out")) }, "Sold out"},
		{"flat item past the end", func() (string, error) { return indexed(itemFunc)(rawArgs(boardGen, 0, 2, "name")) }, ""},
		{"allergen label", func() (string, error) { return indexed(allergenFunc)(rawArgs(boardGen, 1, "label")) }, "Cereals containing gluten"},
		{"allergen past the end", func() (string, error) { return indexed(allergenFunc)(rawArgs(boardGen, 14, "label")) }, ""},
	}
	for _, c := range cases {
		got, err := c.got()
		if err != nil || got != c.want {
			t.Errorf("%s = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	if len(h.entityCalls) != 0 || len(h.calls) != 0 {
		t.Errorf("host calls: %d entities, %d db; want none", len(h.entityCalls), len(h.calls))
	}
}

func TestFuncsBadArgs(t *testing.T) {
	primeBoard(t, snapFixture())
	g := boardGen
	bad := [][]json.RawMessage{
		nil,
		rawArgs(g),
		rawArgs(g, 0),
		rawArgs(0, "slug"),
		rawArgs(g, "0", "slug"),
		rawArgs(g, 1.5, "slug"),
		rawArgs(g, -1, "slug"),
		rawArgs(g, nil, "slug"),
		rawArgs(g, 0, 5),
		rawArgs(g, 0, "slug", "extra"),
		{json.RawMessage(`"` + g + `"`), json.RawMessage(`{`), json.RawMessage(`"slug"`)},
	}
	for i, args := range bad {
		for name, fn := range map[string]func(boardView, []json.RawMessage) string{
			"menu": menuFunc, "menu_section": sectionFunc, "menu_item": itemFunc, "menu_allergen": allergenFunc,
		} {
			if got, err := indexed(fn)(args); got != "" || err != nil {
				t.Errorf("%s with bad args #%d = %q, %v", name, i, got, err)
			}
		}
	}
	for _, args := range [][]json.RawMessage{nil, rawArgs(3), rawArgs("count", "x"), rawArgs(boardGen, 1), rawArgs("gen", "x"), rawArgs(1)} {
		if got, err := boardFunc(args); got != "" || err != nil {
			t.Errorf("menu_board bad args = %q, %v", got, err)
		}
	}
	if got, _ := indexed(sectionFunc)(rawArgs(boardGen, "a", 0, "name")); got != "" {
		t.Errorf("string index = %q", got)
	}
}

func TestSnapshotHostErrorIsAnErrorAndNotCached(t *testing.T) {
	h := newFakeHost(t)
	invalidateBoard()
	t.Cleanup(invalidateBoard)
	if got, err := boardFunc(rawArgs("x", "count")); got != "" || err == nil {
		t.Fatalf("count = %q, %v; want an error", got, err)
	}
	if got, err := indexed(menuFunc)(rawArgs("x", 0, "slug")); got != "" || err == nil {
		t.Errorf("menu = %q, %v; want an error", got, err)
	}
	if got, err := boardFunc(rawArgs("x", "notice")); got != "" || err == nil {
		t.Errorf("notice = %q, %v; want an error", got, err)
	}
	// The host recovers: the next call retries.
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"slug":"a","name":"A","status":"published"}],"next_cursor":null}`, nil
	}
	gen, err := boardFunc(rawArgs("gen"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := boardFunc(rawArgs(gen, "count")); got != "1" || err != nil {
		t.Errorf("count after recovery = %q, %v", got, err)
	}
	if len(h.logs) == 0 {
		t.Error("a host error must be logged")
	}
}

func TestSnapshotZeroMenusIsSuccess(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return `{"items":[],"next_cursor":null}`, nil }
	invalidateBoard()
	t.Cleanup(invalidateBoard)
	gen, _ := boardFunc(rawArgs("gen"))
	if got, err := boardFunc(rawArgs(gen, "count")); got != "" || err != nil {
		t.Errorf("count = %q, %v; want empty success", got, err)
	}
}

func TestSnapshotTTL(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"slug":"a","name":"A","status":"published"}],"next_cursor":null}`, nil
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	orig := menuNow
	menuNow = func() time.Time { return now }
	invalidateBoard()
	t.Cleanup(func() { menuNow = orig; invalidateBoard() })

	gen, _ := boardFunc(rawArgs("gen"))
	for range 3 {
		if got, _ := boardFunc(rawArgs(gen, "count")); got != "1" {
			t.Fatalf("count = %q", got)
		}
	}
	if n := len(h.entityCalls); n != 1 {
		t.Errorf("entities calls within the TTL = %d, want 1", n)
	}
	now = now.Add(menuTTL - time.Millisecond)
	_, _ = boardFunc(rawArgs(gen, "count"))
	if n := len(h.entityCalls); n != 1 {
		t.Errorf("entities calls just before the TTL = %d, want 1", n)
	}
	now = now.Add(2 * time.Millisecond)
	_, _ = boardFunc(rawArgs(gen, "count"))
	if n := len(h.entityCalls); n != 2 {
		t.Errorf("entities calls after the TTL = %d, want 2", n)
	}
}

func twoVersions(t *testing.T) (h *fakeHost, set func(name string)) {
	t.Helper()
	h = newFakeHost(t)
	name := "Burrata"
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"slug":"a","name":"A","status":"published","attributes":{"items":[{"name":"` + name + `","allergens":["milk"]}]}}],"next_cursor":null}`, nil
	}
	invalidateBoard()
	t.Cleanup(invalidateBoard)
	return h, func(n string) { name = n }
}

// One render reads one version: when the menus change mid-render the indexed
// funcs fail instead of mixing two versions into a cached page.
func TestSnapshotMidRenderChangeFailsTheRender(t *testing.T) {
	_, set := twoVersions(t)
	gen, err := boardFunc(rawArgs("gen"))
	if err != nil || gen == "" {
		t.Fatalf("gen = %q, %v", gen, err)
	}
	if got, err := indexed(itemFunc)(rawArgs(gen, 0, 0, 0, "name")); got != "Burrata" || err != nil {
		t.Fatalf("item = %q, %v", got, err)
	}
	set("Grilled leeks")
	invalidateBoard() // this instance's snapshot expires
	if got, err := indexed(itemFunc)(rawArgs(gen, 0, 0, 0, "allergens")); got != "" || err == nil {
		t.Errorf("item after a change = %q, %v; want an error", got, err)
	}
	if got, err := indexed(menuFunc)(rawArgs(gen, 0, "name")); got != "" || err == nil {
		t.Errorf("menu after a change = %q, %v; want an error", got, err)
	}
	// A new render starts from a new token and works.
	gen2, _ := boardFunc(rawArgs("gen"))
	if gen2 == gen {
		t.Fatal("the token must change with the content")
	}
	if got, err := indexed(itemFunc)(rawArgs(gen2, 0, 0, 0, "name")); got != "Grilled leeks" || err != nil {
		t.Errorf("item = %q, %v", got, err)
	}
}

// An instance holding an older snapshot rebuilds once and then agrees.
func TestSnapshotStaleInstanceRebuildsToTheToken(t *testing.T) {
	_, set := twoVersions(t)
	if _, err := boardFunc(rawArgs("gen")); err != nil {
		t.Fatal(err)
	}
	old := boardSnap
	set("Grilled leeks")
	gen, _ := boardFunc(rawArgs("gen")) // another instance saw the new menus
	boardSnap, boardGen = old, boardToken(old)
	if got, err := indexed(itemFunc)(rawArgs(gen, 0, 0, 0, "name")); got != "Grilled leeks" || err != nil {
		t.Errorf("item = %q, %v; want the stale instance to rebuild", got, err)
	}
}

// A host failure after the render started is an error, not an empty answer.
func TestSnapshotFailureMidRenderIsAnError(t *testing.T) {
	h, _ := twoVersions(t)
	gen, _ := boardFunc(rawArgs("gen"))
	invalidateBoard()
	h.entities = func(string, map[string]any) (string, error) { return "", errors.New("unavailable") }
	if got, err := indexed(itemFunc)(rawArgs(gen, 0, 0, 0, "name")); got != "" || err == nil {
		t.Errorf("item = %q, %v; want an error", got, err)
	}
	if got, err := indexed(allergenFunc)(rawArgs(gen, 0, "label")); got != "" || err == nil {
		t.Errorf("allergen = %q, %v; want an error", got, err)
	}
	// Out of range is still an empty success.
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"slug":"a","name":"A","status":"published","attributes":{"items":[{"name":"Burrata","allergens":["milk"]}]}}],"next_cursor":null}`, nil
	}
	if got, err := indexed(itemFunc)(rawArgs(gen, 0, 0, 5, "name")); got != "" || err != nil {
		t.Errorf("past the end = %q, %v", got, err)
	}
}

// count, has_diets, notice and checked are bound to the render token like the
// indexed funcs: a stale instance rebuilds, and fails when the content differs.
func TestBoardFieldsAreBoundToTheToken(t *testing.T) {
	_, set := twoVersions(t)
	gen, _ := boardFunc(rawArgs("gen"))
	old := boardSnap
	set("Grilled leeks")
	invalidateBoard() // the render's token is now outdated
	for _, f := range []string{"count", "has_diets", "notice", "checked"} {
		if got, err := boardFunc(rawArgs(gen, f)); got != "" || !errors.Is(err, errBoardChanged) {
			t.Errorf("%s with an outdated token = %q, %v; want errBoardChanged", f, got, err)
		}
	}
	gen2, _ := boardFunc(rawArgs("gen"))
	boardSnap, boardGen = old, boardToken(old) // this instance missed the edit
	if got, err := boardFunc(rawArgs(gen2, "count")); got != "1" || err != nil {
		t.Errorf("count of a stale instance = %q, %v; want it rebuilt to 1", got, err)
	}
}

// Once a token is known to be outdated, its remaining calls fail at once and
// do not reload the board.
func TestOutdatedTokenFailsWithoutReloading(t *testing.T) {
	h, set := twoVersions(t)
	gen, _ := boardFunc(rawArgs("gen"))
	set("Grilled leeks")
	invalidateBoard()
	if _, err := indexed(itemFunc)(rawArgs(gen, 0, 0, 0, "name")); !errors.Is(err, errBoardChanged) {
		t.Fatalf("first call = %v; want errBoardChanged", err)
	}
	calls := len(h.entityCalls)
	for range 5 {
		if _, err := indexed(itemFunc)(rawArgs(gen, 0, 0, 0, "diets")); !errors.Is(err, errBoardChanged) {
			t.Fatalf("repeat call = %v; want errBoardChanged", err)
		}
	}
	if n := len(h.entityCalls); n != calls {
		t.Errorf("repeat calls with a dead token made %d entity calls", n-calls)
	}
	// A new render still works.
	gen2, _ := boardFunc(rawArgs("gen"))
	if got, err := indexed(itemFunc)(rawArgs(gen2, 0, 0, 0, "name")); got != "Grilled leeks" || err != nil {
		t.Errorf("new render = %q, %v", got, err)
	}
}
