package main

import (
	"net/http"
	"testing"
)

func TestWalkinAddAnywayOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	code, body := adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": "1"}, asEditor, `{"customer_id":1,"add_anyway":true}`)
	if code != http.StatusForbidden {
		t.Errorf("editor add_anyway: %d %v, want 403", code, body)
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls before the refusal", len(h.calls))
	}
}

func TestWalkinBadBody(t *testing.T) {
	newFakeHost(t)
	for _, b := range []string{``, `{}`, `{"customer_id":0}`, `{"customer_id":"1"}`, `{"customer_id":1,"x":2}`, `{"customer_id":9007199254740993}`} {
		if code, _ := adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": "1"}, asEditor, b); code != http.StatusBadRequest {
			t.Errorf("body %q: %d, want 400", b, code)
		}
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": "0"}, asEditor, `{"customer_id":1}`); code != http.StatusBadRequest {
		t.Errorf("session 0: %d, want 400", code)
	}
}

func TestBookSQLDeskGuardWords(t *testing.T) { assertGuardWords(t, bookSQL) }

func TestWalkinProduct(t *testing.T) {
	cr := func(n int) *int { return &n }
	ps := []product{
		{ID: 1, Kind: "drop-in", PriceCents: 2500, Active: true, AppliesTo: "all"},
		{ID: 2, Kind: "drop-in", PriceCents: 2200, Active: true, AppliesTo: "all"},
		{ID: 3, Kind: "pack", Credits: cr(10), PriceCents: 18000, Active: true, AppliesTo: "all"},
		{ID: 4, Kind: "intro", Credits: cr(3), PriceCents: 3900, Active: true, AppliesTo: "all"},
		{ID: 5, Kind: "membership", PriceCents: 9000, Active: true, AppliesTo: "all"},
		{ID: 6, Kind: "pack", PriceCents: 100, Active: true, AppliesTo: "room:1"},
		{ID: 7, Kind: "pack", PriceCents: 100, Active: true, AppliesTo: "category:other"},
		{ID: 8, Kind: "pack", PriceCents: 100, Active: false, AppliesTo: "all"},
	}
	for _, c := range []struct {
		name   string
		ps     []product
		named  int64
		used   bool
		want   int64
		refuse bool
	}{
		{"named pack", ps, 3, false, 3, false},
		{"named intro", ps, 4, false, 4, false},
		{"named intro used falls back to the lowest drop-in", ps, 4, true, 2, false},
		{"named intro used, no drop-in", []product{ps[2], ps[3], ps[4]}, 4, true, 3, false},
		{"named intro used, nothing fits", []product{ps[3], ps[4]}, 4, true, 0, false},
		{"none named, intro used, cheapest pack", []product{ps[2], ps[3], {ID: 9, Kind: "pack", PriceCents: 9000, Active: true, AppliesTo: "all"}}, 0, true, 9, false},
		{"membership", ps, 5, false, 0, true},
		{"room", ps, 6, false, 0, true},
		{"other category", ps, 7, false, 0, true},
		{"archived", ps, 8, false, 0, true},
		{"unknown", ps, 99, false, 0, true},
		{"none named, lowest drop-in", ps, 0, false, 2, false},
		{"none named, only intro", []product{ps[2], ps[3], ps[4]}, 0, false, 4, false},
		{"none named, nothing fits", []product{ps[4]}, 0, false, 0, false},
	} {
		p, refusal := walkinProduct(c.ps, c.named, "yoga", c.used)
		if (refusal != "") != c.refuse {
			t.Errorf("%s: refusal %q", c.name, refusal)
		}
		var got int64
		if p != nil {
			got = p.ID
		}
		if got != c.want {
			t.Errorf("%s: product %d, want %d", c.name, got, c.want)
		}
	}
}

func TestWalkinNegativeProduct(t *testing.T) {
	newFakeHost(t)
	if code, _ := adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": "1"}, asEditor, `{"customer_id":1,"product_id":-1}`); code != http.StatusBadRequest {
		t.Errorf("product -1: %d, want 400", code)
	}
}
