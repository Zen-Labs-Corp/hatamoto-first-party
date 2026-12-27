package main

import "testing"

func TestDayProductValidate(t *testing.T) {
	for _, tc := range []struct {
		kind, want string
	}{
		{"drop-in", ""}, {"pack", ""},
		{"intro", "a day pass is a drop-in or a pack"},
		{"membership", "a day pass is a drop-in or a pack"},
	} {
		n, v := 10, 365
		in := productInput{Name: "Desk", Kind: tc.kind, PriceCents: 2500, AppliesTo: appliesDay}
		switch tc.kind {
		case "pack", "intro":
			in.Credits, in.ValidityDays = &n, &v
		}
		if got := in.validate("EUR"); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.kind, got, tc.want)
		}
	}
}

func TestAppliesToSessionMatrix(t *testing.T) {
	day := product{AppliesTo: "kind:day"}
	all := product{AppliesTo: "all"}
	cat := product{AppliesTo: "category:yoga"}
	for _, tc := range []struct {
		p         product
		kind, cat string
		want      bool
	}{
		{day, "day", "", true}, {all, "day", "", false}, {cat, "day", "yoga", false},
		{day, "class", "", false}, {day, "class", "yoga", false},
		{all, "class", "", true}, {cat, "class", "yoga", true}, {cat, "class", "pilates", false},
	} {
		if got := appliesToSession(tc.p, tc.kind, tc.cat); got != tc.want {
			t.Errorf("%s on %s/%q: %v, want %v", tc.p.AppliesTo, tc.kind, tc.cat, got, tc.want)
		}
	}
}

func TestDayDropInIsNotClassPrice(t *testing.T) {
	ps := []product{
		{ID: 1, Kind: "drop-in", Active: true, PriceCents: 500, AppliesTo: "kind:day"},
		{ID: 2, Kind: "drop-in", Active: true, PriceCents: 2000, AppliesTo: "all"},
	}
	if low := lowestDropIn(ps); low == nil || low.ID != 2 {
		t.Errorf("lowestDropIn = %v, want the class drop-in", low)
	}
	if p := deskProduct(ps, 1, "", false); p == nil || p.ID != 2 {
		t.Errorf("a named day product must not be the desk product, got %v", p)
	}
	if p, why := walkinProduct(ps, 1, "", false); p != nil || why == "" {
		t.Errorf("a day product named for a class walk-in: %v %q", p, why)
	}
}
