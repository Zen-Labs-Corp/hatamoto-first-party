package main

import (
	"encoding/json"
	"time"
	_ "time/tzdata" // the wasm module has no zoneinfo files

	"hatamoto.dev/sdk"
)

// settings is what the plugin reads from the settings document (CONTRACT.md
// section 9). The Stripe secrets are not here: only the lane that uses them
// reads them.
type settings struct {
	StudioName       string `json:"studio_name"`
	Currency         string `json:"currency"`
	Timezone         string `json:"timezone"`
	BookingOpensDays int    `json:"booking_opens_days"`
	MailFromName     string `json:"mail_from_name"`
	LabelCustomer    string `json:"label_customer"`

	// Loc is Timezone resolved; UTC when the name is empty or unknown.
	Loc *time.Location `json:"-"`
}

func defaultSettings() settings {
	return settings{Currency: "EUR", Timezone: "UTC", BookingOpensDays: 14, LabelCustomer: "Client", Loc: time.UTC}
}

// loadSettings reads the settings with one host call. A bad or missing value
// falls back to the contract default, so the admin page keeps working; the
// error is the host's, for callers that care.
func loadSettings() (settings, error) {
	s := defaultSettings()
	var raw json.RawMessage
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return s, err
	}
	if json.Unmarshal(raw, &s) != nil {
		s = defaultSettings()
	}
	if s.BookingOpensDays < 1 || s.BookingOpensDays > 90 {
		s.BookingOpensDays = 14
	}
	s.Loc = time.UTC
	if s.Timezone != "" {
		if loc, err := time.LoadLocation(s.Timezone); err == nil {
			s.Loc = loc
		}
	}
	return s, nil
}

// horizonDays is how many days ahead sessions are generated.
func (s settings) horizonDays() int { return s.BookingOpensDays + 7 }

// lastWeek is the last schedule week (0 is this one) that can hold a session.
func (s settings) lastWeek() int { return (s.horizonDays() - 1) / 7 }

// tzIsDefault reports that the zone in use is UTC because the owner has not
// set one (or set one that does not exist).
func (s settings) tzIsDefault() bool { return s.Loc == time.UTC }
