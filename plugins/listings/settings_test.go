package main

import (
	"slices"
	"testing"

	"hatamoto.dev/sdk"
)

func TestSettingsDefaults(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if !slices.Equal(s.SchemaSlugs, []string{"listing"}) || s.Currency != "GBP" {
		t.Fatalf("settings = %+v", s)
	}
	manifest := loadManifest(t)
	for key, def := range scaffoldSettings {
		if def2 := manifest.Settings.Properties[key].Default; def2 != def {
			t.Errorf("%s manifest default %v, test table %q", key, def2, def)
		}
		if key == "schema_slugs" || key == "currency" {
			continue
		}
		if got := s.attr(key); got != def {
			t.Errorf("attr(%s) = %q, want %q", key, got, def)
		}
	}
	if len(s.Attr) != 14 {
		t.Errorf("%d attribute settings, want 14", len(s.Attr))
	}
}

func TestSettingsSlugList(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"schema_slugs":"listing, offer ,bad slug!,offer,Upper"}`
	s := loadSettings()
	if !slices.Equal(s.SchemaSlugs, []string{"listing", "offer"}) {
		t.Fatalf("slugs = %v", s.SchemaSlugs)
	}
	if !s.accepts("offer") || s.accepts("other") || s.accepts("") {
		t.Error("accepts")
	}
	h.settings = `{"schema_slugs":"a,b,c,d,e,f,g,h,i,j,k,l"}`
	if n := len(loadSettings().SchemaSlugs); n != maxSchemaSlugs {
		t.Errorf("%d slugs, want %d", n, maxSchemaSlugs)
	}
}

func TestSettingsOverridesAndGarbage(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"eur","price_attr":"cost","status_attr":"Bad Name","market_attr":5,"schema_slugs":"!!"}`
	s := loadSettings()
	if s.Currency != "GBP" || s.attr("price_attr") != "cost" || s.attr("status_attr") != "status" ||
		s.attr("market_attr") != "market" || !slices.Equal(s.SchemaSlugs, []string{"listing"}) {
		t.Fatalf("settings = %+v", s)
	}
	h.settings = `{"currency":"EUR"}`
	if loadSettings().Currency != "EUR" {
		t.Error("valid currency not kept")
	}
}

func TestSettingsHostErrorFallsBack(t *testing.T) {
	callHost = func(fn string, _, _ any) error {
		if fn != sdk.FnSettingsGet {
			t.Fatalf("unexpected host call %q", fn)
		}
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	t.Cleanup(func() { callHost = nil })
	s := loadSettings()
	if s.Currency != "GBP" || !s.accepts("listing") || s.attr("price_attr") != "price" {
		t.Fatalf("settings = %+v", s)
	}
}
