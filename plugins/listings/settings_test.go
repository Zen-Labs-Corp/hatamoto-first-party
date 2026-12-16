package main

import (
	"slices"
	"strings"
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

func TestSettingsEnquiryDefaults(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if s.EnquiryForm != "listing-enquiry" || s.OwnerEmail != "" || !s.OwnerCopy || s.VisitLabel != "Viewing" {
		t.Fatalf("settings = %+v", s)
	}
}

func TestSettingsEnquiryValues(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"enquiry_form":"my-form","owner_email":"owner@example.com","owner_copy":false,"visit_label":"  Appointment\n"}`
	s := loadSettings()
	if s.EnquiryForm != "my-form" || s.OwnerEmail != "owner@example.com" || s.OwnerCopy || s.VisitLabel != "Appointment" {
		t.Fatalf("settings = %+v", s)
	}
	h.settings = `{"owner_email":"Name <a@example.com>","owner_copy":"false","enquiry_form":"Bad Slug!","visit_label":"   "}`
	s = loadSettings()
	if s.OwnerEmail != "" || !s.OwnerCopy || s.EnquiryForm != "listing-enquiry" || s.VisitLabel != "Viewing" {
		t.Fatalf("garbage settings = %+v", s)
	}
	h.settings = `{"visit_label":"` + strings.Repeat("x", 80) + `"}`
	if n := len([]rune(loadSettings().VisitLabel)); n != 40 {
		t.Errorf("visit_label has %d runes, want 40", n)
	}
}

func TestSettingsEnquiryHostError(t *testing.T) {
	h := newFakeHost(t)
	callHost0 := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return callHost0(fn, args, out)
	}
	_ = h
	s := loadSettings()
	if s.EnquiryForm != "listing-enquiry" || !s.OwnerCopy || s.VisitLabel != "Viewing" {
		t.Fatalf("settings = %+v", s)
	}
}

func TestValidEmail(t *testing.T) {
	for in, want := range map[string]bool{
		"jo@example.com": true, "": false, "bad": false, "Jo <jo@example.com>": false,
		"a@b": true, "jo@example.com\n": false, strings.Repeat("a", 250) + "@e.com": false,
	} {
		if got := validEmail(in); got != want {
			t.Errorf("validEmail(%q) = %v", in, got)
		}
	}
}

func TestSettingsSearch(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if s.PerPage != 12 || !slices.Equal(s.ArchivedStatuses, []string{"sold", "let"}) || !slices.Equal(s.HiddenStatuses, []string{"withdrawn"}) {
		t.Fatalf("defaults = %+v", s)
	}
	h.settings = `{"per_page":24,"archived_statuses":"sold, let ,,sold","hidden_statuses":"draft,gone"}`
	s = loadSettings()
	if s.PerPage != 24 || !slices.Equal(s.ArchivedStatuses, []string{"sold", "let"}) || !slices.Equal(s.HiddenStatuses, []string{"draft", "gone"}) {
		t.Fatalf("overrides = %+v", s)
	}
	h.settings = `{"per_page":"30"}`
	if s = loadSettings(); s.PerPage != 30 {
		t.Errorf("numeric text per_page = %d", s.PerPage)
	}
	for _, bad := range []string{`0`, `49`, `"x"`, `12.5`, `null`, `true`} {
		h.settings = `{"per_page":` + bad + `,"archived_statuses":" , ","hidden_statuses":5}`
		s = loadSettings()
		if s.PerPage != 12 || !slices.Equal(s.ArchivedStatuses, []string{"sold", "let"}) || !slices.Equal(s.HiddenStatuses, []string{"withdrawn"}) {
			t.Errorf("per_page %s: %+v", bad, s)
		}
	}
	many := make([]string, 30)
	for i := range many {
		many[i] = "s" + strings.Repeat("x", i)
	}
	if got := parseStatuses(strings.Join(many, ",")); len(got) != maxStatuses {
		t.Errorf("%d statuses kept, want %d", len(got), maxStatuses)
	}
}

func TestSettingsAlerts(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if s.AlertsPath != "/alerts" || s.AlertFrequency != "daily" || s.DigestPerRun != 50 || s.PerVisitorDay != 5 || s.PerNetworkDay != 20 {
		t.Fatalf("defaults = %+v", s)
	}
	h.settings = `{"alerts_path":"/saved-searches","alert_frequency":"weekly","alerts_digest_per_run":"80","alerts_per_visitor_day":9,"alerts_per_network_day":500}`
	s = loadSettings()
	if s.AlertsPath != "/saved-searches" || s.AlertFrequency != "weekly" || s.DigestPerRun != 80 || s.PerVisitorDay != 9 || s.PerNetworkDay != 500 {
		t.Fatalf("overrides = %+v", s)
	}
	h.settings = `{"alerts_path":"alerts","alert_frequency":"hourly","alerts_digest_per_run":201,"alerts_per_visitor_day":0,"alerts_per_network_day":1001}`
	s = loadSettings()
	if s.AlertsPath != "/alerts" || s.AlertFrequency != "daily" || s.DigestPerRun != 50 || s.PerVisitorDay != 5 || s.PerNetworkDay != 20 {
		t.Fatalf("invalid values kept: %+v", s)
	}
}
