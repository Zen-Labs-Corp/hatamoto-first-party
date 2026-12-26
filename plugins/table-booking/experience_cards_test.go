package main

import "testing"

func TestBuildExpCardsFieldsAndOrder(t *testing.T) {
	es := []entry{
		{Slug: "late", Name: "Late", Status: "published", Path: "/experiences/late", SortOrder: 2,
			Attributes: map[string]any{"code": "late", "price_per_person": "100"}},
		{Slug: "tasting", Name: "Tasting", Status: "published", Path: "/experiences/tasting", URL: "https://example.com/experiences/tasting", SortOrder: 1,
			Attributes: map[string]any{"code": "tasting", "price_per_person": "85.00", "summary": "Seven courses",
				"guests_min": 2.0, "guests_max": 8.0, "duration_minutes": 120.0, "gallery": []any{"/img/t.jpg"}}},
		{Slug: "draft", Name: "Draft", Status: "draft", Attributes: map[string]any{"code": "draft"}},
		{Slug: "no-code", Name: "No code", Status: "published", Attributes: map[string]any{}},
		{Slug: "bad-code", Name: "Bad", Status: "published", Attributes: map[string]any{"code": "Bad Code"}},
	}
	got := buildExpCards(es, "EUR")
	if len(got) != 2 {
		t.Fatalf("cards = %d, want 2: %+v", len(got), got)
	}
	want := expCardView{Code: "tasting", Name: "Tasting", URL: "https://example.com/experiences/tasting", Summary: "Seven courses",
		Price: "€85", Guests: "2 to 8 guests", Duration: "2 h", Photo: "/img/t.jpg"}
	if got[0] != want {
		t.Errorf("first = %+v, want %+v", got[0], want)
	}
	if got[1].Name != "Late" || got[1].URL != "/experiences/late" || got[1].Photo != "" {
		t.Errorf("second = %+v", got[1])
	}
	if h := got[0].bookHref(); h != "/reserve?exp=tasting" {
		t.Errorf("bookHref = %q", h)
	}
}

func TestExpLowestPriceUsesMinorUnits(t *testing.T) {
	a := map[string]any{"price_per_person": "100", "price_options": []any{
		map[string]any{"label": "A", "price": "65"},
		map[string]any{"label": "B", "price": "30.50"},
		map[string]any{"label": "C", "price": "bad"},
	}}
	if got := expLowestPrice(a, "EUR"); got != "€30.50" {
		t.Errorf("lowest = %q, want €30.50", got)
	}
	if got := expLowestPrice(map[string]any{"price_per_person": "100", "price_options": []any{map[string]any{"price": "65"}}}, "EUR"); got != "€65" {
		t.Errorf("lowest = %q, want €65", got)
	}
	if got := expLowestPrice(map[string]any{"price_per_person": "abc"}, "EUR"); got != "" {
		t.Errorf("invalid price = %q, want empty", got)
	}
}

func TestExpGuestsAndDuration(t *testing.T) {
	for _, c := range []struct {
		lo, hi any
		want   string
	}{
		{2.0, 8.0, "2 to 8 guests"}, {4.0, 4.0, "4 guests"}, {nil, 8.0, "Up to 8 guests"},
		{2.0, nil, "From 2 guests"}, {nil, nil, ""}, {0.0, 60.0, "1 to 50 guests"}, {nil, 60.0, "Up to 50 guests"}, {8.0, 2.0, ""}, {2.5, "x", "From 2 guests"},
	} {
		if got := expGuestsText(c.lo, c.hi); got != c.want {
			t.Errorf("guests(%v,%v) = %q, want %q", c.lo, c.hi, got, c.want)
		}
	}
	for _, c := range []struct {
		v    any
		want string
	}{{90.0, "90 min"}, {180.0, "3 h"}, {10.0, "15 min"}, {721.0, "12 h"}, {nil, ""}} {
		v, _ := expCardFrom(entry{Slug: "x", Attributes: map[string]any{"code": "x", "price_per_person": "50", "duration_minutes": c.v}}, "EUR")
		if v.Duration != c.want {
			t.Errorf("duration(%v) = %q, want %q", c.v, v.Duration, c.want)
		}
	}
}

func TestBuildExpCardsOnlyBookable(t *testing.T) {
	ok := map[string]any{"code": "ok", "price_per_person": "50"}
	with := func(k string, v any) map[string]any {
		m := map[string]any{"code": "x", "price_per_person": "50"}
		m[k] = v
		return m
	}
	opt := func(l, p string) []any { return []any{map[string]any{"label": l, "price": p}} }
	for name, a := range map[string]map[string]any{
		"no price":      {"code": "x"},
		"bad price":     with("price_per_person", "38.5"),
		"blank label":   with("price_options", opt(" ", "38")),
		"long label":    with("price_options", opt(string(make([]byte, 61)), "38")),
		"bad opt price": with("price_options", opt("A", "oops")),
	} {
		if got := buildExpCards([]entry{{Slug: "x", Status: "published", Attributes: a}}, "EUR"); len(got) != 0 {
			t.Errorf("%s: listed %+v", name, got)
		}
	}
	if got := buildExpCards([]entry{{Slug: "ok", Status: "published", Attributes: ok}}, "EUR"); len(got) != 1 {
		t.Errorf("valid entry not listed: %+v", got)
	}
}

func TestExpCardNameFallback(t *testing.T) {
	a := map[string]any{"code": "dinner", "price_per_person": "50"}
	if v, _ := expCardFrom(entry{Name: " ", Attributes: a}, "EUR"); v.Name != "dinner" {
		t.Errorf("name = %q, want code", v.Name)
	}
	if v, _ := expCardFrom(entry{Name: " ", Slug: "the-dinner", Attributes: a}, "EUR"); v.Name != "the-dinner" {
		t.Errorf("name = %q, want slug", v.Name)
	}
}

func TestBuildExpCardsOptionsOnly(t *testing.T) {
	opts := []any{map[string]any{"label": "Adult", "price": "25.00"}, map[string]any{"label": "Child", "price": "10.00"}}
	es := []entry{
		{Slug: "guided-walk", Name: "Guided walk", Status: "published", Attributes: map[string]any{"code": "guided-walk", "price_options": opts}},
		{Slug: "bad-base", Name: "Bad", Status: "published", Attributes: map[string]any{"code": "bad-base", "price_per_person": "x", "price_options": opts}},
		{Slug: "bad-opt", Name: "Bad", Status: "published", Attributes: map[string]any{"code": "bad-opt", "price_options": []any{map[string]any{"label": "", "price": "5"}}}},
		{Slug: "none", Name: "None", Status: "published", Attributes: map[string]any{"code": "none"}},
	}
	got := buildExpCards(es, "EUR")
	if len(got) != 1 || got[0].Code != "guided-walk" || got[0].Price != "€10" {
		t.Fatalf("cards = %+v, want only guided-walk from €10", got)
	}
}
