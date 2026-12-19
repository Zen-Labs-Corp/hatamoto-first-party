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
	if len(s.Attr) != 18 {
		t.Errorf("%d attribute settings, want 18", len(s.Attr))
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

func TestSettingsMapDefaults(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if s.DefaultPrecision != "area" || s.AreaRadiusM != 500 || s.TileURL != defaultTileURL ||
		s.TileCredit != defaultTileCredit || s.Geocoder != "nominatim" ||
		s.GeocoderKey != "" || s.SiteHost != "" || s.OfficeAddress != "" {
		t.Fatalf("map defaults = %+v", s)
	}
}

func TestSettingsMapValues(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"default_location_precision":"exact","area_radius_m":"750","tile_url":"https://tiles.example.com/{z}/{x}/{y}.png",
"tile_attribution":" Tiles by Example ","geocoder":"maptiler","geocoder_key":"k-123","site_host":"Example.com","office_address":"1 High Street, Town"}`
	s := loadSettings()
	if s.DefaultPrecision != "exact" || s.AreaRadiusM != 750 || s.TileURL != "https://tiles.example.com/{z}/{x}/{y}.png" ||
		s.TileCredit != "Tiles by Example" || s.Geocoder != "maptiler" || s.GeocoderKey != "k-123" ||
		s.SiteHost != "example.com" || s.OfficeAddress != "1 High Street, Town" {
		t.Fatalf("map values = %+v", s)
	}
}

func TestSettingsMapInvalidFallsBack(t *testing.T) {
	h := newFakeHost(t)
	for _, bad := range []string{
		`{"default_location_precision":"city","area_radius_m":50}`,
		`{"area_radius_m":5001,"geocoder":"bing"}`,
		`{"area_radius_m":"big","site_host":"not a host"}`,
		`{"tile_url":"http://tiles.example.com/{z}/{x}/{y}.png"}`,
		`{"tile_url":"https://tiles.example.com/{z}/{x}.png"}`,
		`{"tile_url":"https://tiles.example.com/{z}/{x}/{y}.png\"onload=x"}`,
	} {
		h.settings = bad
		s := loadSettings()
		if s.DefaultPrecision != "area" || s.AreaRadiusM != 500 || s.TileURL != defaultTileURL ||
			s.Geocoder != "nominatim" || s.SiteHost != "" {
			t.Errorf("%s: settings = %+v", bad, s)
		}
	}
}

func TestSettingsEmptyTileURLTurnsMapsOff(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"tile_url":"","tile_attribution":""}`
	s := loadSettings()
	if s.TileURL != "" || s.credit() != "" {
		t.Fatalf("tile url %q credit %q, want maps off", s.TileURL, s.credit())
	}
}

func TestSettingsCredit(t *testing.T) {
	s := defaultSettings()
	if s.credit() != defaultTileCredit {
		t.Errorf("credit = %q", s.credit())
	}
	s.TileCredit = ""
	s.TileURL = "https://tiles.example.com/{z}/{x}/{y}.png"
	if got := s.credit(); got != "Map tiles: tiles.example.com" {
		t.Errorf("credit = %q", got)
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

func TestSettingsReviews(t *testing.T) {
	h := newFakeHost(t)
	want := func(s settings, hold string, min, max, hours, perDay int) {
		t.Helper()
		if s.ReviewHold != hold || s.ReviewMinChars != min || s.ReviewMaxChars != max || s.ReviewConfirmHours != hours || s.ReviewsPerVisitorDay != perDay {
			t.Fatalf("review settings = %+v", s)
		}
	}
	h.settings = `{}`
	want(loadSettings(), "first", 50, 2000, 24, 3)
	h.settings = `{"review_hold":"all","review_min_chars":"20","review_max_chars":500,"review_confirm_hours":48,"reviews_per_visitor_day":7}`
	want(loadSettings(), "all", 20, 500, 48, 7)
	h.settings = `{"review_hold":"none"}`
	want(loadSettings(), "none", 50, 2000, 24, 3)
	for name, raw := range map[string]string{
		"bad hold":       `{"review_hold":"x"}`,
		"zero min":       `{"review_min_chars":0}`,
		"huge max":       `{"review_max_chars":99999}`,
		"zero hours":     `{"review_confirm_hours":0}`,
		"too many a day": `{"reviews_per_visitor_day":51}`,
	} {
		h.settings = raw
		t.Run(name, func(t *testing.T) { want(loadSettings(), "first", 50, 2000, 24, 3) })
	}
	h.settings = `{"review_min_chars":300,"review_max_chars":200}`
	want(loadSettings(), "first", 50, 2000, 24, 3)
}

func TestSettingsPayment(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if s.PayDepositPct != 10 || s.PayRatePct != 5 || s.PayYears != 25 {
		t.Fatalf("defaults = %d %v %d", s.PayDepositPct, s.PayRatePct, s.PayYears)
	}
	h.settings = `{"payment_deposit_percent":20,"payment_rate_percent":4.256,"payment_years":30}`
	s = loadSettings()
	if s.PayDepositPct != 20 || s.PayRatePct != 4.26 || s.PayYears != 30 {
		t.Fatalf("numbers = %d %v %d", s.PayDepositPct, s.PayRatePct, s.PayYears)
	}
	h.settings = `{"payment_deposit_percent":"15","payment_rate_percent":"3.5","payment_years":"40"}`
	s = loadSettings()
	if s.PayDepositPct != 15 || s.PayRatePct != 3.5 || s.PayYears != 40 {
		t.Fatalf("text = %d %v %d", s.PayDepositPct, s.PayRatePct, s.PayYears)
	}
	for _, raw := range []string{
		`{"payment_deposit_percent":96,"payment_rate_percent":26,"payment_years":51}`,
		`{"payment_deposit_percent":-1,"payment_rate_percent":-0.5,"payment_years":0}`,
		`{"payment_deposit_percent":"x","payment_rate_percent":"NaN","payment_years":"1e2"}`,
		`{"payment_deposit_percent":true,"payment_rate_percent":[1],"payment_years":{}}`,
	} {
		h.settings = raw
		s = loadSettings()
		if s.PayDepositPct != 10 || s.PayRatePct != 5 || s.PayYears != 25 {
			t.Errorf("%s: got %d %v %d", raw, s.PayDepositPct, s.PayRatePct, s.PayYears)
		}
	}
}

func TestSettingsRefAttrs(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	for k, want := range map[string]string{"category_attr": "categories", "hours_attr": "hours", "schema_type_attr": "schema_type", "summary_attr": "summary"} {
		if got := s.attr(k); got != want {
			t.Errorf("%s default = %q, want %q", k, got, want)
		}
	}
	h.settings = `{"category_attr":"tags","hours_attr":"Bad Name","schema_type_attr":"kind_of","summary_attr":""}`
	s = loadSettings()
	for k, want := range map[string]string{"category_attr": "tags", "hours_attr": "hours", "schema_type_attr": "kind_of", "summary_attr": "summary"} {
		if got := s.attr(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestSettingsContributors(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if s.SigninMinutes != 15 || s.SessionDays != 30 || s.ClaimMaxManagers != 3 || s.ClaimCodeMinutes != 15 ||
		s.ClaimCodeTries != 5 || s.ClaimAutoApprove != "listed_and_domain" || s.ClaimRefused != nil {
		t.Fatalf("defaults = %+v", s)
	}
	h.settings = `{"signin_minutes":30,"session_days":90,"claim_max_managers":5,"claim_code_minutes":10,"claim_code_tries":7,"claim_auto_approve":"none","claim_refused_domains":"Example.NET, bad_domain, example.org"}`
	s = loadSettings()
	if s.SigninMinutes != 30 || s.SessionDays != 90 || s.ClaimMaxManagers != 5 || s.ClaimCodeMinutes != 10 ||
		s.ClaimCodeTries != 7 || s.ClaimAutoApprove != "none" || !slices.Equal(s.ClaimRefused, []string{"example.net", "example.org"}) {
		t.Fatalf("overrides = %+v", s)
	}
	h.settings = `{"signin_minutes":4,"session_days":366,"claim_max_managers":11,"claim_code_minutes":61,"claim_code_tries":2,"claim_auto_approve":"all"}`
	s = loadSettings()
	if s.SigninMinutes != 15 || s.SessionDays != 30 || s.ClaimMaxManagers != 3 || s.ClaimCodeMinutes != 15 ||
		s.ClaimCodeTries != 5 || s.ClaimAutoApprove != "listed_and_domain" {
		t.Fatalf("out of range = %+v", s)
	}
}

func TestSettingsSuggestFields(t *testing.T) {
	h := newFakeHost(t)
	for _, tc := range []struct {
		json string
		want []string
	}{
		{`{}`, suggestAllow},
		{`{"suggest_fields":""}`, suggestAllow},
		{`{"suggest_fields":"name,address"}`, nil},
		{`{"suggest_fields":"none"}`, nil},
		{`{"suggest_fields":7}`, suggestAllow},
		{`{"suggest_fields":" Phone ,WEBSITE,phone,bogus"}`, []string{"phone", "website"}},
	} {
		h.settings = tc.json
		if got := loadSettings().SuggestFields; !slices.Equal(got, tc.want) {
			t.Errorf("%s: SuggestFields = %v, want %v", tc.json, got, tc.want)
		}
	}
}

func TestSettingsHoldNewLinkHosts(t *testing.T) {
	h := newFakeHost(t)
	for raw, want := range map[string]bool{
		`{}`:                            true,
		`{"hold_new_link_hosts":false}`: false,
		`{"hold_new_link_hosts":true}`:  true,
		`{"hold_new_link_hosts":"no"}`:  true,
	} {
		h.settings = raw
		if got := loadSettings().HoldNewLinkHosts; got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
}

func TestSettingsSubmit(t *testing.T) {
	h := newFakeHost(t)
	for raw, want := range map[string]struct {
		hold   string
		months int
	}{
		`{}`:                                   {"first", 24},
		`{"submit_hold":"every"}`:              {"first", 24},
		`{"submit_hold":"off"}`:                {"first", 24},
		`{"submit_hold":""}`:                   {"first", 24},
		`{"submit_hold":"none"}`:               {"none", 24},
		`{"submit_hold":"all"}`:                {"all", 24},
		`{"contributor_retention_months":0}`:   {"first", 24},
		`{"contributor_retention_months":500}`: {"first", 24},
		`{"contributor_retention_months":6}`:   {"first", 6},
	} {
		h.settings = raw
		if s := loadSettings(); s.SubmitHold != want.hold || s.RetentionMonths != want.months {
			t.Errorf("%s: hold %q months %d, want %+v", raw, s.SubmitHold, s.RetentionMonths, want)
		}
	}
}
