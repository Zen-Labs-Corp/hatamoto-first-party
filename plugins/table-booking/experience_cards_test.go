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
		{2.0, nil, "From 2 guests"}, {nil, nil, ""}, {0.0, 51.0, ""}, {2.5, "x", ""},
	} {
		if got := expGuestsText(c.lo, c.hi); got != c.want {
			t.Errorf("guests(%v,%v) = %q, want %q", c.lo, c.hi, got, c.want)
		}
	}
	for _, c := range []struct {
		v    any
		want string
	}{{90.0, "90 min"}, {180.0, "3 h"}, {10.0, ""}, {721.0, ""}, {nil, ""}} {
		v, _ := expCardFrom(entry{Slug: "x", Attributes: map[string]any{"code": "x", "duration_minutes": c.v}}, "EUR")
		if v.Duration != c.want {
			t.Errorf("duration(%v) = %q, want %q", c.v, v.Duration, c.want)
		}
	}
}
