package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestSettingsDefaults(t *testing.T) {
	h := newFakeHost(t)
	s := loadSettings()
	if s.Timezone != "UTC" || s.Currency != "EUR" || s.TestLeadHours != 48 || s.TestValidDays != 183 ||
		s.DepositPercentDefault != 25 || s.Loc != time.UTC {
		t.Errorf("defaults = %+v", s)
	}
	_ = h
}

func TestSettingsNormalize(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Mars/Base","currency":"euro","test_lead_hours":9000,"test_valid_days":0,"deposit_percent_default":101}`
	s := loadSettings()
	if s.Timezone != "UTC" || s.Loc != time.UTC || s.Currency != "EUR" ||
		s.TestLeadHours != 48 || s.TestValidDays != 183 || s.DepositPercentDefault != 25 {
		t.Errorf("normalized = %+v", s)
	}
	h.settings = `{"timezone":"Europe/Rome","currency":"CHF","test_lead_hours":12}`
	s = loadSettings()
	if s.Loc.String() != "Europe/Rome" || s.Currency != "CHF" || s.TestLeadHours != 12 {
		t.Errorf("loaded = %+v", s)
	}
}

func TestSettingsRetentionDefaultsAndClamps(t *testing.T) {
	h := newFakeHost(t)
	if s := loadSettings(); s.RetentionClientMonths != 24 || s.RetentionTestMonths != 24 {
		t.Errorf("defaults = %d, %d", s.RetentionClientMonths, s.RetentionTestMonths)
	}
	h.settings = `{"retention_client_months":5,"retention_test_months":121}`
	if s := loadSettings(); s.RetentionClientMonths != 24 || s.RetentionTestMonths != 24 {
		t.Errorf("out of range = %d, %d, want the defaults", s.RetentionClientMonths, s.RetentionTestMonths)
	}
	h.settings = `{"retention_client_months":60,"retention_test_months":6}`
	if s := loadSettings(); s.RetentionClientMonths != 60 || s.RetentionTestMonths != 6 {
		t.Errorf("in range = %d, %d", s.RetentionClientMonths, s.RetentionTestMonths)
	}
}

func TestSettingsFailOpen(t *testing.T) {
	newFakeHost(t)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	defer func() { callHost = orig }()
	if s := loadSettings(); s.Currency != "EUR" || s.Loc != time.UTC {
		t.Errorf("fallback = %+v", s)
	}
}

// A write route must never store local times at UTC because the settings
// could not be read or the time zone does not load.
func TestWriteRoutesRefuseWithoutTimezone(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"target_ok":true,"id":1,"hits":[]}`, nil }
	routes := map[string]string{"/admin/bookings": phoneBody, "/admin/blocks": blockBody, "/admin/time-off": timeOffBody}

	h.settings = `{"timezone":"Europe/Roma"}`
	for path, body := range routes {
		if code, _ := adminPost(t, path, nil, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s with a bad zone = %d, want 400", path, code)
		}
	}
	if s := loadSettings(); s.Loc != time.UTC || s.BadTimezone != "Europe/Roma" {
		t.Errorf("reads keep the UTC default: %+v", s)
	}

	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return orig(fn, args, out)
	}
	defer func() { callHost = orig }()
	for path, body := range routes {
		if code, _ := adminPost(t, path, nil, asOwner, body); code != http.StatusServiceUnavailable {
			t.Errorf("%s with no settings = %d, want 503", path, code)
		}
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d database calls, want none", n)
	}
}

func TestSettingsBookingDefaults(t *testing.T) {
	newFakeHost(t)
	s := loadSettings()
	if s.SlotStepMinutes != 15 || s.HorizonDays != 90 || s.MinNoticeMinutes != 120 || s.HoldMinutes != 10 ||
		s.CancelWindowHours != 48 || s.ReminderHours != 24 || s.AnyoneRule != "first_free" ||
		s.ContactEmail != "" || s.Phone != "" || s.Address != "" {
		t.Errorf("defaults = %+v", s)
	}
}

func TestSettingsBookingClamps(t *testing.T) {
	cases := []struct {
		name, json string
		ok         func(settings) bool
	}{
		{"step 17", `{"slot_step_minutes":17}`, func(s settings) bool { return s.SlotStepMinutes == 15 }},
		{"step 3", `{"slot_step_minutes":3}`, func(s settings) bool { return s.SlotStepMinutes == 15 }},
		{"step 30", `{"slot_step_minutes":30}`, func(s settings) bool { return s.SlotStepMinutes == 30 }},
		{"horizon", `{"horizon_days":400}`, func(s settings) bool { return s.HorizonDays == 90 }},
		{"horizon ok", `{"horizon_days":7}`, func(s settings) bool { return s.HorizonDays == 7 }},
		{"notice", `{"min_notice_minutes":-1}`, func(s settings) bool { return s.MinNoticeMinutes == 120 }},
		{"notice zero", `{"min_notice_minutes":0}`, func(s settings) bool { return s.MinNoticeMinutes == 0 }},
		{"hold", `{"hold_minutes":4}`, func(s settings) bool { return s.HoldMinutes == 10 }},
		{"hold max", `{"hold_minutes":30}`, func(s settings) bool { return s.HoldMinutes == 30 }},
		{"window", `{"cancel_window_hours":337}`, func(s settings) bool { return s.CancelWindowHours == 48 }},
		{"window zero", `{"cancel_window_hours":0}`, func(s settings) bool { return s.CancelWindowHours == 0 }},
		{"reminder", `{"reminder_hours":1}`, func(s settings) bool { return s.ReminderHours == 24 }},
		{"rule", `{"anyone_rule":"random"}`, func(s settings) bool { return s.AnyoneRule == "first_free" }},
		{"bad email", `{"contact_email":"not an email"}`, func(s settings) bool { return s.ContactEmail == "" }},
		{"email", `{"contact_email":"desk@salon.example"}`, func(s settings) bool { return s.ContactEmail == "desk@salon.example" }},
		{"long phone", `{"phone":"` + strings.Repeat("1", 41) + `"}`, func(s settings) bool { return s.Phone == "" }},
		{"phone", `{"phone":"+44 20 7946 0000"}`, func(s settings) bool { return s.Phone == "+44 20 7946 0000" }},
		{"control in address", `{"address":"1 High St\nTown"}`, func(s settings) bool { return s.Address == "" }},
		{"long address", `{"address":"` + strings.Repeat("a", 301) + `"}`, func(s settings) bool { return s.Address == "" }},
		{"address", `{"address":"1 High St, Town"}`, func(s settings) bool { return s.Address == "1 High St, Town" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFakeHost(t)
			h.settings = c.json
			if s := loadSettings(); !c.ok(s) {
				t.Errorf("%s -> %+v", c.json, s)
			}
		})
	}
}

func TestSettingsVisitDefaults(t *testing.T) {
	newFakeHost(t)
	s := loadSettings()
	if s.AreaType != "service-area" || s.TravelMinutes != 30 || s.AfterVisitEmail || s.ReviewURL != "" {
		t.Errorf("defaults = %+v", s)
	}
}

func TestSettingsVisitClamps(t *testing.T) {
	cases := []struct {
		name, json string
		ok         func(settings) bool
	}{
		{"area ok", `{"area_type":"coverage-zone"}`, func(s settings) bool { return s.AreaType == "coverage-zone" }},
		{"area upper", `{"area_type":"Area"}`, func(s settings) bool { return s.AreaType == "service-area" }},
		{"area digit first", `{"area_type":"1area"}`, func(s settings) bool { return s.AreaType == "service-area" }},
		{"area empty", `{"area_type":""}`, func(s settings) bool { return s.AreaType == "service-area" }},
		{"area long", `{"area_type":"a` + strings.Repeat("b", 63) + `"}`, func(s settings) bool { return s.AreaType == "service-area" }},
		{"travel zero", `{"travel_minutes":0}`, func(s settings) bool { return s.TravelMinutes == 0 }},
		{"travel 45", `{"travel_minutes":45}`, func(s settings) bool { return s.TravelMinutes == 45 }},
		{"travel rounds down", `{"travel_minutes":47}`, func(s settings) bool { return s.TravelMinutes == 45 }},
		{"travel max", `{"travel_minutes":240}`, func(s settings) bool { return s.TravelMinutes == 240 }},
		{"travel over", `{"travel_minutes":241}`, func(s settings) bool { return s.TravelMinutes == 30 }},
		{"travel negative", `{"travel_minutes":-5}`, func(s settings) bool { return s.TravelMinutes == 30 }},
		{"email on", `{"after_visit_email":true}`, func(s settings) bool { return s.AfterVisitEmail }},
		{"review https", `{"review_url":"https://reviews.example/kelford"}`, func(s settings) bool { return s.ReviewURL == "https://reviews.example/kelford" }},
		{"review http", `{"review_url":"http://reviews.example/kelford"}`, func(s settings) bool { return s.ReviewURL == "" }},
		{"review relative", `{"review_url":"/reviews"}`, func(s settings) bool { return s.ReviewURL == "" }},
		{"review no host", `{"review_url":"https://"}`, func(s settings) bool { return s.ReviewURL == "" }},
		{"review script", `{"review_url":"javascript:alert(1)"}`, func(s settings) bool { return s.ReviewURL == "" }},
		{"review long", `{"review_url":"https://reviews.example/` + strings.Repeat("a", 500) + `"}`, func(s settings) bool { return s.ReviewURL == "" }},
		{"review space", `{"review_url":"https://reviews.example/a b"}`, func(s settings) bool { return s.ReviewURL == "" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFakeHost(t)
			h.settings = c.json
			if s := loadSettings(); !c.ok(s) {
				t.Errorf("%s -> %+v", c.json, s)
			}
		})
	}
}

func TestSettingsModeDefaults(t *testing.T) {
	newFakeHost(t)
	s := loadSettings()
	if s.DiscreetMessages || s.AskBirthDate != "off" || s.IntakeLinkKey != "" || !s.AcceptingNew {
		t.Errorf("defaults = %+v", s)
	}
}

func TestSettingsModeNormalize(t *testing.T) {
	key := "pik1_" + strings.Repeat("A", 43)
	cases := []struct {
		name, json string
		ok         func(settings) bool
	}{
		{"discreet on", `{"discreet_messages":true}`, func(s settings) bool { return s.DiscreetMessages }},
		{"birth optional", `{"ask_birth_date":"optional"}`, func(s settings) bool { return s.AskBirthDate == "optional" }},
		{"birth required", `{"ask_birth_date":"required"}`, func(s settings) bool { return s.AskBirthDate == "required" }},
		{"birth unknown", `{"ask_birth_date":"always"}`, func(s settings) bool { return s.AskBirthDate == "off" }},
		{"key ok", `{"intake_link_key":"` + key + `"}`, func(s settings) bool { return s.IntakeLinkKey == key }},
		{"key short", `{"intake_link_key":"pik1_abc"}`, func(s settings) bool { return s.IntakeLinkKey == "" }},
		{"key wrong prefix", `{"intake_link_key":"sk_` + strings.Repeat("A", 45) + `"}`, func(s settings) bool { return s.IntakeLinkKey == "" }},
		{"accepting off", `{"accepting_new":false}`, func(s settings) bool { return !s.AcceptingNew }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFakeHost(t)
			h.settings = c.json
			if s := loadSettings(); !c.ok(s) {
				t.Errorf("%s -> %+v", c.json, s)
			}
		})
	}
}

func TestVoucherSettings(t *testing.T) {
	h := newFakeHost(t)
	s := loadSettings()
	if s.VoucherValidityMonths != 60 || s.VoucherAmounts != "25,50,100" || s.VoucherMin != 10 ||
		s.VoucherMax != 500 || s.VoucherPrefix != "" || s.RetentionVoucherYears != 6 {
		t.Errorf("defaults = %+v", s)
	}
	h.settings = `{"voucher_validity_months":24,"voucher_amounts":"20,40","voucher_min":5,"voucher_max":200,"voucher_prefix":"GV","retention_voucher_years":3}`
	s = loadSettings()
	if s.VoucherValidityMonths != 24 || s.VoucherAmounts != "20,40" || s.VoucherMin != 5 ||
		s.VoucherMax != 200 || s.VoucherPrefix != "GV" || s.RetentionVoucherYears != 3 {
		t.Errorf("loaded = %+v", s)
	}
	h.settings = `{"voucher_validity_months":121,"voucher_amounts":"5;6","voucher_min":0,"voucher_max":99999,"voucher_prefix":"gv","retention_voucher_years":11}`
	s = loadSettings()
	if s.VoucherValidityMonths != 60 || s.VoucherAmounts != "25,50,100" || s.VoucherMin != 10 ||
		s.VoucherMax != 500 || s.VoucherPrefix != "" || s.RetentionVoucherYears != 6 {
		t.Errorf("out of range = %+v", s)
	}
	h.settings = `{"voucher_min":300,"voucher_max":100}`
	if s = loadSettings(); s.VoucherMin != 10 || s.VoucherMax != 500 {
		t.Errorf("max below min = %d..%d, want the defaults", s.VoucherMin, s.VoucherMax)
	}
}

func TestVoucherAmountsMinor(t *testing.T) {
	cases := []struct {
		cur, amounts string
		want         []int64
		min, max     int64
	}{
		{"EUR", "25,50,100", []int64{2500, 5000, 10000}, 1000, 50000},
		{"JPY", "25,50", []int64{25, 50}, 10, 500},
		{"KWD", "25,50", []int64{25000, 50000}, 10000, 500000},
		{"EUR", "50,0,50,20", []int64{5000, 2000}, 1000, 50000},
	}
	for _, c := range cases {
		s := defaultSettings()
		s.Currency, s.VoucherAmounts = c.cur, c.amounts
		got := s.voucherAmountsMinor()
		if len(got) != len(c.want) {
			t.Errorf("%s %s = %v, want %v", c.cur, c.amounts, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s %s = %v, want %v", c.cur, c.amounts, got, c.want)
			}
		}
		if lo, hi := s.voucherBoundsMinor(); lo != c.min || hi != c.max {
			t.Errorf("%s bounds = %d..%d, want %d..%d", c.cur, lo, hi, c.min, c.max)
		}
	}
}
