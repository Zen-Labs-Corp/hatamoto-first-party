package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func loadWith(t *testing.T, doc string) settings {
	t.Helper()
	h := newFakeHost(t)
	h.settings = doc
	s, ok := loadSettings()
	if !ok {
		t.Fatal("loadSettings reported a host failure")
	}
	return s
}

func TestSettingsDefaults(t *testing.T) {
	s := loadWith(t, `{}`)
	if !reflect.DeepEqual(s, defaultSettings()) {
		t.Errorf("defaults = %+v", s)
	}
	if s.Currency != "GBP" || s.Min != 1 || s.Max != 10000 || s.NotifyMode != "daily" ||
		s.RetentionYears != 7 || s.MaxSessions != 20 || s.StatementText != defaultStatement {
		t.Errorf("defaults = %+v", s)
	}
	if !reflect.DeepEqual(s.Frequencies, []string{"monthly", "yearly", "one_off"}) {
		t.Errorf("frequencies = %v", s.Frequencies)
	}
	if len(s.presetsFor("one_off")) != 3 || len(s.presetsFor("monthly")) != 3 || len(s.presetsFor("yearly")) != 3 || s.stripeReady() {
		t.Errorf("presets %v, ready %v", s.Presets, s.stripeReady())
	}
}

func TestGiftAidSettings(t *testing.T) {
	if s := loadWith(t, `{"gift_aid_scope":"forever"}`); s.GiftAidScope != "enduring" || s.GiftAidEnabled {
		t.Errorf("bad scope = %+v", s)
	}
	if s := loadWith(t, `{"gift_aid_scope":"this_gift","gift_aid_enabled":true}`); s.GiftAidScope != "this_gift" || !s.GiftAidEnabled {
		t.Errorf("this_gift = %+v", s)
	}
	long := strings.Repeat("é", 2100)
	if s := loadWith(t, `{"gift_aid_text":"  `+long+`  "}`); len([]rune(s.GiftAidText)) != 2000 {
		t.Errorf("text runes = %d", len([]rune(s.GiftAidText)))
	}
	if s := loadWith(t, `{"gift_aid_enabled":true,"currency":"EUR"}`); s.giftAidOn() {
		t.Error("Gift Aid is on for EUR")
	}
	if s := loadWith(t, `{"gift_aid_enabled":true}`); !s.giftAidOn() {
		t.Error("Gift Aid is off for GBP")
	}
	s := loadWith(t, `{}`)
	if w := s.giftAidWording(); !strings.Contains(w, "past 4 years. I am a UK taxpayer") {
		t.Errorf("enduring wording = %q", w)
	}
	s = loadWith(t, `{"gift_aid_scope":"this_gift","receipt_sender_name":"Riverside Trust"}`)
	if w := s.giftAidWording(); !strings.HasPrefix(w, "I want to Gift Aid this gift to Riverside Trust. I am a UK taxpayer") || strings.Contains(w, "future") {
		t.Errorf("this_gift wording = %q", w)
	}
	s = loadWith(t, `{"receipt_sender_name":"Riverside Trust"}`)
	if w := s.giftAidWording(); !strings.Contains(w, "past 4 years to Riverside Trust. I am") {
		t.Errorf("named wording = %q", w)
	}
	s = loadWith(t, `{"gift_aid_text":"My words"}`)
	if s.giftAidWording() != "My words" {
		t.Errorf("owner wording = %q", s.giftAidWording())
	}
}

func TestSettingsHostFailure(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `[1]`
	if s, ok := loadSettings(); !ok || !reflect.DeepEqual(s, defaultSettings()) {
		t.Errorf("malformed document: ok=%v", ok)
	}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(string, any, any) error { return errors.New("down") }
	if s, ok := loadSettings(); ok || !reflect.DeepEqual(s, defaultSettings()) {
		t.Errorf("host error: ok=%v", ok)
	}
}

func TestSettingsClamps(t *testing.T) {
	cases := []struct {
		name, doc string
		check     func(settings) bool
	}{
		{"min below 1", `{"min_amount":0}`, func(s settings) bool { return s.Min == 1 }},
		{"max below min", `{"min_amount":50,"max_amount":20}`, func(s settings) bool { return s.Min == 50 && s.Max == 50 }},
		{"bad max type", `{"max_amount":"x"}`, func(s settings) bool { return s.Max == 10000 }},
		{"presets filtered", `{"min_amount":20,"max_amount":60}`, func(s settings) bool {
			return len(s.presetsFor("one_off")) == 2 && s.presetsFor("one_off")[0].Amount == 25 && len(s.presetsFor("monthly")) == 1
		}},
		{"presets capped", `{"presets":{"one_off":[{"amount":1},{"amount":2},{"amount":3},{"amount":4},{"amount":5},{"amount":6},{"amount":7}]}}`,
			func(s settings) bool {
				return len(s.presetsFor("one_off")) == 6 && s.presetsFor("one_off")[5].Amount == 6
			}},
		{"yearly presets", `{"presets":{"yearly":[{"amount":120,"label":"heats a room"}],"daily":[{"amount":5}]}}`, func(s settings) bool {
			y := s.presetsFor("yearly")
			_, daily := s.Presets["daily"]
			return len(y) == 1 && y[0].Label == "heats a room" && !daily && len(s.presetsFor("monthly")) == 3
		}},
		{"bad currency", `{"currency":"gbp"}`, func(s settings) bool { return s.Currency == "GBP" }},
		{"currency", `{"currency":"JPY"}`, func(s settings) bool { return s.Currency == "JPY" }},
		{"sessions out of range", `{"max_sessions_per_minute":5000}`, func(s settings) bool { return s.MaxSessions == 20 }},
		{"sessions", `{"max_sessions_per_minute":3}`, func(s settings) bool { return s.MaxSessions == 3 }},
		{"retention out of range", `{"retention_years":11}`, func(s settings) bool { return s.RetentionYears == 7 }},
		{"short retention", `{"retention_years":2}`, func(s settings) bool { return s.RetentionYears == 2 }},
		{"short retention with gift aid", `{"retention_years":2,"gift_aid_enabled":true}`, func(s settings) bool { return s.RetentionYears == 4 }},
		{"long retention with gift aid", `{"retention_years":9,"gift_aid_enabled":true}`, func(s settings) bool { return s.RetentionYears == 9 }},
		{"notify mode", `{"notify_mode":"each"}`, func(s settings) bool { return s.NotifyMode == "each" }},
		{"bad notify mode", `{"notify_mode":"hourly"}`, func(s settings) bool { return s.NotifyMode == "daily" }},
		{"notify email", `{"notify_email":"a@b.example"}`, func(s settings) bool { return s.NotifyEmail == "a@b.example" }},
		{"bad notify email", `{"notify_email":"a b@c"}`, func(s settings) bool { return s.NotifyEmail == "" }},
		{"frequencies", `{"frequencies":["one_off","one_off","daily","yearly"]}`, func(s settings) bool {
			return reflect.DeepEqual(s.Frequencies, []string{"one_off", "yearly"})
		}},
		{"no valid frequency", `{"frequencies":["daily"]}`, func(s settings) bool { return len(s.Frequencies) == 3 }},
		{"empty statement kept", `{"statement_text":""}`, func(s settings) bool { return s.StatementText == "" }},
		{"long statement capped", `{"statement_text":"` + strings.Repeat("x", 600) + `"}`, func(s settings) bool { return len(s.StatementText) == 500 }},
		{"status", `{"nonprofit_status":"UKTrust"}`, func(s settings) bool { return s.NonprofitStatus == "UKTrust" }},
		{"bad status", `{"nonprofit_status":"a b"}`, func(s settings) bool { return s.NonprofitStatus == "" }},
		{"designation types", `{"designation_types":["campaign","Bad","campaign"]}`, func(s settings) bool {
			return reflect.DeepEqual(s.DesignationTypes, []string{"campaign"})
		}},
	}
	for _, c := range cases {
		if s := loadWith(t, c.doc); !c.check(s) {
			t.Errorf("%s: %s gave %+v", c.name, c.doc, s)
		}
	}
}

func TestFundsAlwaysStartWithWhereMostNeeded(t *testing.T) {
	s := loadWith(t, `{}`)
	if f := s.funds(); len(f) != 1 || f[0] != (fund{"where_most_needed", "Where most needed"}) {
		t.Errorf("funds = %v", f)
	}
	s = loadWith(t, `{"funds":[
		{"slug":"roof","label":"Roof repair"},
		{"slug":"where_most_needed","label":"Mine"},
		{"slug":"roof","label":"Again"},
		{"slug":"Bad","label":"x"},
		{"slug":"nolabel","label":" "},
		{"slug":"well","label":"Clean water"}]}`)
	want := []fund{{"where_most_needed", "Where most needed"}, {"roof", "Roof repair"}, {"well", "Clean water"}}
	if got := s.funds(); !reflect.DeepEqual(got, want) {
		t.Errorf("funds = %v, want %v", got, want)
	}
}

func TestStripeReady(t *testing.T) {
	const key, hook = "sk_test_abcdefghij12", "whsec_abcdefghij12"
	cases := []struct {
		name, doc string
		want      bool
	}{
		{"both", `{"stripe_secret_key":"` + key + `","stripe_webhook_secret":"` + hook + `"}`, true},
		{"restricted live key", `{"stripe_secret_key":"rk_live_abcdefghij12","stripe_webhook_secret":"` + hook + `"}`, true},
		{"no hook", `{"stripe_secret_key":"` + key + `"}`, false},
		{"bad key", `{"stripe_secret_key":"pk_test_abcdefghij12","stripe_webhook_secret":"` + hook + `"}`, false},
		{"short key", `{"stripe_secret_key":"sk_test_abc","stripe_webhook_secret":"` + hook + `"}`, false},
		{"bad hook", `{"stripe_secret_key":"` + key + `","stripe_webhook_secret":"whsec_ab"}`, false},
		{"none", `{}`, false},
	}
	for _, c := range cases {
		if got := loadWith(t, c.doc).stripeReady(); got != c.want {
			t.Errorf("%s: stripeReady = %v", c.name, got)
		}
	}
}

// A stored null leaves the target untouched; it must not leak the previous key's value.
func TestSettingsNullDoesNotLeak(t *testing.T) {
	s := loadWith(t, `{"gift_aid_scope":"enduring","gift_aid_text":null}`)
	if s.GiftAidText != "" {
		t.Errorf("gift_aid_text = %q", s.GiftAidText)
	}
}
