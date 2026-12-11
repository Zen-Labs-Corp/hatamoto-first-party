package main

import (
	"net/http"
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
