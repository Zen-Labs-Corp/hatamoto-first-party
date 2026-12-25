package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// TestDefaultsMatchManifest keeps the Go fallback and the manifest default
// from drifting apart.
func TestDefaultsMatchManifest(t *testing.T) {
	var m struct {
		Settings struct {
			Properties struct {
				RequestForms struct {
					Default json.RawMessage `json:"default"`
				} `json:"request_forms"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(m.Settings.Properties.RequestForms.Default, &want); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(defaultRequestForms)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	// Roles the default leaves unmapped marshal as "": drop them to compare.
	prune(got)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("Go default %v differs from the manifest default %v", got, want)
	}
}

func prune(v any) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			prune(e)
		}
	case map[string]any:
		for k, e := range x {
			if e == "" || e == nil {
				delete(x, k)
				continue
			}
			prune(e)
		}
	}
}

func TestFormFor(t *testing.T) {
	newFakeHost(t).settings = "{}"
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := s.formFor("quote-request"); !ok || f.Map.Email != "email" || len(f.Map.Photos) != 3 {
		t.Fatalf("quote-request = %+v %v", f, ok)
	}
	if _, ok := s.formFor("contact"); ok {
		t.Fatal("contact must not be watched by default")
	}
	if s.RetentionOpenMonths != 12 || s.RetentionAcceptedYears != 6 {
		t.Fatalf("retention = %d %d", s.RetentionOpenMonths, s.RetentionAcceptedYears)
	}
}

func TestDefaultEnquiryForm(t *testing.T) {
	newFakeHost(t).settings = "{}"
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.RequestForms) != 3 {
		t.Fatalf("default forms = %d, want 3", len(s.RequestForms))
	}
	f, ok := s.formFor("enquiry")
	if !ok || f.Map.Date != "date" || f.Map.Units != "units" || f.Map.Resource != "resource" || f.Map.Budget != "budget" {
		t.Fatalf("enquiry = %+v %v", f, ok)
	}
	for _, id := range []string{"date", "units", "resource", "budget"} {
		if !f.Map.mapped()[id] {
			t.Errorf("%s is not in mapped()", id)
		}
	}
}

func TestLoadSettingsCustomAndMalformed(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"request_forms":[{"form":"x","map":{"email":"mail","photos":["p"]}}],"notify_email":"a@b.c"}`
	s, err := loadSettings()
	if err != nil || len(s.RequestForms) != 1 || s.RequestForms[0].Map.Email != "mail" || s.NotifyEmail != "a@b.c" {
		t.Fatalf("custom = %+v %v", s, err)
	}
	if got := s.RequestForms[0].Map.mapped(); !got["mail"] || !got["p"] || len(got) != 2 {
		t.Fatalf("mapped = %v", got)
	}
	for _, bad := range []string{`"text"`, `5`, `["a","b"]`, `{"a":1}`, `null`, `[null]`} {
		h.settings = `{"request_forms":` + bad + `}`
		s, err := loadSettings()
		if err != nil || !reflect.DeepEqual(s.RequestForms, defaultRequestForms) {
			t.Errorf("request_forms %s -> %+v %v, want defaults", bad, s.RequestForms, err)
		}
	}
	h.settings = `{"request_forms":[]}`
	if s, err := loadSettings(); err != nil || len(s.RequestForms) != 0 {
		t.Errorf("explicit empty list -> %+v %v, want none", s.RequestForms, err)
	}
}

func TestLoadSettingsHostError(t *testing.T) {
	h := newFakeHost(t)
	h.settings = ""
	if _, err := loadSettings(); err == nil {
		t.Fatal("a settings.get error must be returned")
	}
}

func TestLoadSettingsQuoteDefaults(t *testing.T) {
	h := newFakeHost(t)
	for _, raw := range []string{`{}`, `{"currency":"eur","tax_rate_bp":-1,"deposit_rule":"x","deposit_percent":101,"valid_days":0,"deposit_fixed_minor":-5}`} {
		h.settings = raw
		s, err := loadSettings()
		if err != nil {
			t.Fatal(err)
		}
		if s.Currency != "EUR" || s.TaxRateBP != 0 || s.PricesIncludeTax || s.DepositRule != "percent" || s.DepositPercent != 20 ||
			s.DepositFixedMinor != 0 || s.ValidDays != 30 || s.QuotePrefix != "Q-" || s.QuoteTerms != "" || s.CancellationNotice != "" {
			t.Errorf("%s -> %+v", raw, s)
		}
	}
}

func TestLoadSettingsQuoteCustom(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP","tax_rate_bp":2000,"prices_include_tax":true,"deposit_rule":"fixed","deposit_percent":0,"deposit_fixed_minor":5000,"valid_days":14,"quote_prefix":"","quote_terms":"Pay in 14 days","cancellation_notice":"No refunds"}`
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.Currency != "GBP" || s.TaxRateBP != 2000 || !s.PricesIncludeTax || s.DepositRule != "fixed" || s.DepositPercent != 0 ||
		s.DepositFixedMinor != 5000 || s.ValidDays != 14 || s.QuotePrefix != "" || s.QuoteTerms != "Pay in 14 days" || s.CancellationNotice != "No refunds" {
		t.Errorf("custom = %+v", s)
	}
	h.settings = `{"quote_prefix":"` + strings.Repeat("x", 30) + `","quote_terms":"` + strings.Repeat("é", 4100) + `"}`
	s, _ = loadSettings()
	if len([]rune(s.QuotePrefix)) != 16 || len([]rune(s.QuoteTerms)) != 4000 {
		t.Errorf("caps: prefix %d terms %d", len([]rune(s.QuotePrefix)), len([]rune(s.QuoteTerms)))
	}
}

func TestLoadSettingsClient(t *testing.T) {
	h := newFakeHost(t)
	goodKey, goodHook := "sk_test_"+strings.Repeat("a", 24), "whsec_"+strings.Repeat("b", 24)
	for _, c := range []struct {
		name, raw string
		days      []int
		early     bool
		text      string
		ready     bool
	}{
		{"defaults", `{}`, []int{3, 7}, false, defaultEarlyStartText, false},
		{"explicit empty days", `{"follow_up_days":[]}`, []int{}, false, defaultEarlyStartText, false},
		{"null days", `{"follow_up_days":null}`, []int{3, 7}, false, defaultEarlyStartText, false},
		{"range, duplicates and order", `{"follow_up_days":[9,0,3,61,9,-2,1]}`, []int{1, 3, 9}, false, defaultEarlyStartText, false},
		{"at most five", `{"follow_up_days":[7,6,5,4,3,2,1]}`, []int{1, 2, 3, 4, 5}, false, defaultEarlyStartText, false},
		{"blank early text", `{"early_start_request":true,"early_start_text":"  "}`, []int{3, 7}, true, defaultEarlyStartText, false},
		{"custom early text", `{"early_start_text":"Start now"}`, []int{3, 7}, false, "Start now", false},
		{"early text cap", `{"early_start_text":"` + strings.Repeat("é", 400) + `"}`, []int{3, 7}, false, strings.Repeat("é", 300), false},
		{"good stripe values", `{"stripe_secret_key":"` + goodKey + `","stripe_webhook_secret":"` + goodHook + `"}`, []int{3, 7}, false, defaultEarlyStartText, true},
		{"only the key", `{"stripe_secret_key":"` + goodKey + `"}`, []int{3, 7}, false, defaultEarlyStartText, false},
		{"bad stripe values", `{"stripe_secret_key":"pk_test_aaaaaaaaaaaa","stripe_webhook_secret":"whsec_short"}`, []int{3, 7}, false, defaultEarlyStartText, false},
	} {
		h.settings = c.raw
		s, err := loadSettings()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !reflect.DeepEqual(s.FollowUpDays, c.days) || s.EarlyStartRequest != c.early || s.EarlyStartText != c.text || s.stripeReady() != c.ready {
			t.Errorf("%s: days %v early %v text %.20q ready %v", c.name, s.FollowUpDays, s.EarlyStartRequest, s.EarlyStartText, s.stripeReady())
		}
	}
	h.settings = `{"stripe_secret_key":"bad"}`
	if s, _ := loadSettings(); s.StripeKey != "" {
		t.Error("a bad Stripe key was kept")
	}
}

func TestLoadSettingsNoMatchURL(t *testing.T) {
	h := newFakeHost(t)
	for raw, want := range map[string]string{
		`{}`:                                     "/contact",
		`{"no_match_url":"/contact#callback"}`:   "/contact#callback",
		`{"no_match_url":"/emergency"}`:          "/emergency",
		`{"no_match_url":"//evil.example"}`:      "/contact",
		`{"no_match_url":"https://x.example/"}`:  "/contact",
		`{"no_match_url":"javascript:alert(1)"}`: "/contact",
		`{"no_match_url":"/\\\\x"}`:              "/contact",
		`{"no_match_url":""}`:                    "/contact",
	} {
		h.settings = raw
		s, err := loadSettings()
		if err != nil || s.NoMatchURL != want {
			t.Errorf("%s: got %q (%v), want %q", raw, s.NoMatchURL, err, want)
		}
	}
}

func TestLoadSettingsReview(t *testing.T) {
	h := newFakeHost(t)
	long := `{"review_link":"https://x.example/` + strings.Repeat("a", 490) + `"}`
	for raw, want := range map[string]struct {
		on   bool
		link string
	}{
		`{}`:                       {true, ""},
		`{"review_request":false}`: {false, ""},
		`{"review_link":"https://g.page/r/abc/review"}`: {true, "https://g.page/r/abc/review"},
		`{"review_link":"http://x.example/r"}`:          {true, "http://x.example/r"},
		`{"review_link":"javascript:alert(1)"}`:         {true, ""},
		`{"review_link":"//x.example"}`:                 {true, ""},
		`{"review_link":"https://"}`:                    {true, ""},
		`{"review_link":"https://x.example/a b"}`:       {true, ""},
		long: {true, ""},
	} {
		h.settings = raw
		s, err := loadSettings()
		if err != nil || s.ReviewRequest != want.on || s.ReviewLink != want.link {
			t.Errorf("%.60s: got %v %q (%v), want %v %q", raw, s.ReviewRequest, s.ReviewLink, err, want.on, want.link)
		}
	}
}
