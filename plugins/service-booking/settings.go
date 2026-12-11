package main

import (
	"encoding/json"
	"net/http"
	"time"
	_ "time/tzdata" // wasm has no zoneinfo

	"hatamoto.dev/sdk"
)

// settings is the subset of the plugin settings this part reads. The Stripe
// keys are never read here and never logged.
type settings struct {
	Timezone              string `json:"timezone"`
	Currency              string `json:"currency"`
	TestLeadHours         int64  `json:"test_lead_hours"`
	TestValidDays         int64  `json:"test_valid_days"`
	DepositPercentDefault int64  `json:"deposit_percent_default"`

	// Loc is Timezone loaded; UTC when the name is unknown.
	Loc *time.Location `json:"-"`
	// BadTimezone is the configured name that did not load ("" when fine).
	BadTimezone string `json:"-"`
}

func defaultSettings() settings {
	return settings{
		Timezone: "UTC", Currency: "EUR", TestLeadHours: 48, TestValidDays: 183,
		DepositPercentDefault: 25, Loc: time.UTC,
	}
}

// UnmarshalJSON starts from the defaults so a missing key keeps its default,
// then normalizes what was read.
func (s *settings) UnmarshalJSON(b []byte) error {
	type plain settings
	p := plain(defaultSettings())
	err := json.Unmarshal(b, &p)
	*s = settings(p)
	s.normalize()
	return err
}

// normalize replaces an out-of-range or malformed value by its default. It
// never fails.
func (s *settings) normalize() {
	d := defaultSettings()
	if len(s.Currency) != 3 || !isUpperASCII(s.Currency) {
		s.Currency = d.Currency
	}
	s.Loc, s.BadTimezone = time.UTC, ""
	if loc, err := time.LoadLocation(s.Timezone); err == nil && s.Timezone != "" {
		s.Loc = loc
	} else {
		if s.Timezone != "" {
			s.BadTimezone = s.Timezone
		}
		s.Timezone = d.Timezone
	}
	s.TestLeadHours = clamp(s.TestLeadHours, 0, 720, d.TestLeadHours)
	s.TestValidDays = clamp(s.TestValidDays, 1, 730, d.TestValidDays)
	s.DepositPercentDefault = clamp(s.DepositPercentDefault, 0, 100, d.DepositPercentDefault)
}

// loadSettings is for admin routes: a host error gives the defaults (fail
// open) and nothing is logged.
func loadSettings() settings {
	s := defaultSettings()
	if err := callHost("settings.get", struct{}{}, &s); err != nil {
		return defaultSettings()
	}
	return s
}

// loadSettingsStrict is for writes that depend on a setting (the currency
// scale of stored prices): a host error is returned, never defaulted.
func loadSettingsStrict() (settings, error) {
	s := defaultSettings()
	err := callHost("settings.get", struct{}{}, &s)
	return s, err
}

// loadWriteSettings is for routes that turn local time into stored time: a
// host error or a time zone that does not load refuses the request, so
// nothing is ever stored at UTC by mistake.
func loadWriteSettings() (settings, *sdk.HTTPResponse) {
	s := defaultSettings()
	if err := callHost("settings.get", struct{}{}, &s); err != nil {
		r := unavailable()
		return s, &r
	}
	if s.BadTimezone != "" {
		r := failReply(http.StatusBadRequest, "the time zone setting is not a valid time zone name; fix it in the plugin settings")
		return s, &r
	}
	return s, nil
}

// clamp returns def when v is outside lo..hi.
func clamp(v, lo, hi, def int64) int64 {
	if v < lo || v > hi {
		return def
	}
	return v
}

func isUpperASCII(v string) bool {
	for _, r := range v {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}
