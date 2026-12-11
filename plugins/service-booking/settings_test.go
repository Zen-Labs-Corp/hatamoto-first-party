package main

import (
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
