package main

import (
	"encoding/json"
	"errors"
	"testing"
)

func ptr(n int64) *int64 { return &n }

func TestPriceText(t *testing.T) {
	for _, c := range []struct {
		name  string
		f     priceFacts
		to    int64
		hasTo bool
		cur   string
		want  string
	}{
		{"range", priceFacts{From: ptr(6800), Lo: ptr(6800), Hi: ptr(6800)}, 9000, true, "EUR", "68 to 90"},
		{"to not above from", priceFacts{From: ptr(6800), Lo: ptr(6800), Hi: ptr(6800)}, 6800, true, "EUR", "68"},
		{"to below from", priceFacts{From: ptr(6800), Lo: ptr(6800), Hi: ptr(6800)}, 5000, true, "EUR", "68"},
		{"overrides differ", priceFacts{From: ptr(5200), Lo: ptr(5200), Hi: ptr(6400)}, 0, false, "EUR", "from 52"},
		{"range wins over overrides", priceFacts{From: ptr(5200), Lo: ptr(5200), Hi: ptr(6400)}, 9000, true, "EUR", "52 to 90"},
		{"equal overrides", priceFacts{From: ptr(7000), Lo: ptr(7000), Hi: ptr(7000)}, 0, false, "EUR", "70"},
		{"decimals", priceFacts{From: ptr(3850), Lo: ptr(3850), Hi: ptr(3850)}, 0, false, "EUR", "38.50"},
		{"no price", priceFacts{}, 0, false, "EUR", ""},
		{"only from", priceFacts{From: ptr(4000)}, 0, false, "EUR", "40"},
		{"to without from", priceFacts{}, 9000, true, "EUR", ""},
	} {
		if got := priceText(c.f, c.to, c.hasTo, c.cur); got != c.want {
			t.Errorf("%s: priceText = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPriceToArg(t *testing.T) {
	for _, c := range []struct {
		raw   string
		cents int64
		ok    bool
	}{
		{`68`, 6800, true},
		{`"68"`, 6800, true},
		{`38.5`, 3850, true},
		{`null`, 0, false},
		{`""`, 0, false},
		{`"x"`, 0, false},
		{`-1`, 0, false},
		{`{`, 0, false},
		{`true`, 0, false},
	} {
		cents, ok := priceToArg(json.RawMessage(c.raw), "EUR")
		if cents != c.cents || ok != c.ok {
			t.Errorf("priceToArg(%s) = %d, %v; want %d, %v", c.raw, cents, ok, c.cents, c.ok)
		}
	}
}

func TestLoadPriceFactsBadID(t *testing.T) {
	h := newFakeHost(t)
	for _, id := range []string{"bad id!", "", "../x", "a/b"} {
		if _, ok, _ := loadPriceFacts(id); ok {
			t.Errorf("loadPriceFacts(%q) ok", id)
		}
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d host calls for bad ids", n)
	}
}

func TestLoadPriceFactsFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("boom") }
	if _, ok, err := loadPriceFacts("cut"); ok || err == nil {
		t.Errorf("db error: ok=%v err=%v", ok, err)
	}
	h.answer = func(call) (string, error) {
		return `{"active":true,"bookable":true,"from":6800,"lo":6800,"hi":7500}`, nil
	}
	f, ok, err := loadPriceFacts("cut")
	if !ok || err != nil || !f.Active || !f.Bookable || *f.From != 6800 || *f.Hi != 7500 {
		t.Errorf("facts = %+v, %v, %v", f, ok, err)
	}
	if n := len(h.dbCalls()); n != 2 {
		t.Errorf("%d db calls, want 2 (one per call)", n)
	}
}

func TestPriceFactsSQLGuard(t *testing.T) { assertGuardWords(t, priceFactsSQL) }
