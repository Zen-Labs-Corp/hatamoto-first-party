package main

import (
	"encoding/json"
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
	boardSnap, boardTime, boardOK = b, now, true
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
		{"count", func() (string, error) { return boardFunc(rawArgs("count")) }, "2"},
		{"has_diets", func() (string, error) { return boardFunc(rawArgs("has_diets")) }, "1"},
		{"notice", func() (string, error) { return boardFunc(rawArgs("notice")) }, "Ask us."},
		{"checked", func() (string, error) { return boardFunc(rawArgs("checked")) }, "18 Dec 2026"},
		{"unknown board field", func() (string, error) { return boardFunc(rawArgs("nope")) }, ""},
		{"slug", func() (string, error) { return safe(menuFunc)(rawArgs(0, "slug")) }, "lunch"},
		{"name", func() (string, error) { return safe(menuFunc)(rawArgs(1, "name")) }, "Wine"},
		{"served", func() (string, error) { return safe(menuFunc)(rawArgs(0, "served")) }, "Tue to Sat"},
		{"notes", func() (string, error) { return safe(menuFunc)(rawArgs(0, "notes")) }, "Cash free"},
		{"updated", func() (string, error) { return safe(menuFunc)(rawArgs(0, "updated")) }, "Fri 18 Dec, 15:40"},
		{"url", func() (string, error) { return safe(menuFunc)(rawArgs(0, "url")) }, "https://example.com/menu/lunch"},
		{"url falls back to path", func() (string, error) { return safe(menuFunc)(rawArgs(1, "url")) }, "/menu/wine"},
		{"menu past the end", func() (string, error) { return safe(menuFunc)(rawArgs(2, "slug")) }, ""},
		{"section name", func() (string, error) { return safe(sectionFunc)(rawArgs(0, 0, "name")) }, "Starters"},
		{"section items", func() (string, error) { return safe(sectionFunc)(rawArgs(0, 0, "items")) }, "2"},
		{"section past the end", func() (string, error) { return safe(sectionFunc)(rawArgs(0, 1, "name")) }, ""},
		{"item name", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 0, "name")) }, "Soup"},
		{"item description", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 0, "description")) }, "Leek"},
		{"item price", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 0, "price")) }, "€5.50"},
		{"item photo", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 0, "photo")) }, "/a.jpg"},
		{"item classes", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 0, "classes")) }, "tb-d-vegan tb-d-vegetarian"},
		{"item diets", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 0, "diets")) }, "Vegan"},
		{"item allergens", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 0, "allergens")) }, "Celery"},
		{"sold out", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 1, "sold_out")) }, "Sold out"},
		{"not sold out", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 0, "sold_out")) }, ""},
		{"item past the end", func() (string, error) { return safe(itemFunc)(rawArgs(0, 0, 2, "name")) }, ""},
		{"allergen label", func() (string, error) { return safe(allergenFunc)(rawArgs(1, "label")) }, "Cereals containing gluten"},
		{"allergen past the end", func() (string, error) { return safe(allergenFunc)(rawArgs(14, "label")) }, ""},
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
	bad := [][]json.RawMessage{
		nil,
		rawArgs(0),
		rawArgs("0", "slug"),
		rawArgs(1.5, "slug"),
		rawArgs(-1, "slug"),
		rawArgs(nil, "slug"),
		rawArgs(0, 5),
		rawArgs(0, "slug", "extra"),
		{json.RawMessage(`{`), json.RawMessage(`"slug"`)},
	}
	for i, args := range bad {
		for name, fn := range map[string]func([]json.RawMessage) string{
			"menu": menuFunc, "menu_section": sectionFunc, "menu_item": itemFunc, "menu_allergen": allergenFunc,
		} {
			if got, err := safe(fn)(args); got != "" || err != nil {
				t.Errorf("%s with bad args #%d = %q, %v", name, i, got, err)
			}
		}
	}
	for _, args := range [][]json.RawMessage{nil, rawArgs(3), rawArgs("count", "x"), rawArgs(1)} {
		if got, err := boardFunc(args); got != "" || err != nil {
			t.Errorf("menu_board bad args = %q, %v", got, err)
		}
	}
	if got, _ := safe(sectionFunc)(rawArgs("a", 0, "name")); got != "" {
		t.Errorf("string index = %q", got)
	}
}

func TestSnapshotHostErrorIsAnErrorAndNotCached(t *testing.T) {
	h := newFakeHost(t)
	invalidateBoard()
	t.Cleanup(invalidateBoard)
	if got, err := boardFunc(rawArgs("count")); got != "" || err == nil {
		t.Fatalf("count = %q, %v; want an error", got, err)
	}
	if got, err := boardFunc(rawArgs("notice")); got != "" || err != nil {
		t.Errorf("notice = %q, %v; only count may fail", got, err)
	}
	if got, _ := safe(menuFunc)(rawArgs(0, "slug")); got != "" {
		t.Errorf("menu = %q", got)
	}
	// The host recovers: the next call retries.
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"slug":"a","name":"A","status":"published"}],"next_cursor":null}`, nil
	}
	if got, err := boardFunc(rawArgs("count")); got != "1" || err != nil {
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
	if got, err := boardFunc(rawArgs("count")); got != "" || err != nil {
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

	for range 3 {
		if got, _ := boardFunc(rawArgs("count")); got != "1" {
			t.Fatalf("count = %q", got)
		}
	}
	if n := len(h.entityCalls); n != 1 {
		t.Errorf("entities calls within the TTL = %d, want 1", n)
	}
	now = now.Add(menuTTL - time.Millisecond)
	_, _ = boardFunc(rawArgs("count"))
	if n := len(h.entityCalls); n != 1 {
		t.Errorf("entities calls just before the TTL = %d, want 1", n)
	}
	now = now.Add(2 * time.Millisecond)
	_, _ = boardFunc(rawArgs("count"))
	if n := len(h.entityCalls); n != 2 {
		t.Errorf("entities calls after the TTL = %d, want 2", n)
	}
}
