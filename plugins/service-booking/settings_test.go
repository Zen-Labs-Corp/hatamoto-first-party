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
