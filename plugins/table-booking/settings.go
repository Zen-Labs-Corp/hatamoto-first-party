package main

import (
	"strings"
	"time"
	_ "time/tzdata" // the wasm module has no zoneinfo files

	"hatamoto.dev/sdk"
)

// now is the clock of the engine; tests move it with setNow.
var now = time.Now

// engineSettings are the settings the booking engine reads. Every number is
// clamped to the range of the settings schema, so a hand-edited value never
// reaches the date or SQL arithmetic.
type engineSettings struct {
	Loc                                                                *time.Location
	WindowDays, CutoffMin, PartyMax, HoldMin, WalkinPct, ReminderHours int
	DietDays, MaxHolds, EnquiryMonths, BookingMonths                   int
	// Currency is the ISO code payments are taken in, CancelHours the free
	// cancellation window of a deposit or guarantee without its own, Promo
	// whether Checkout shows the promotion code field.
	Currency                       string
	CancelHours                    int
	Promo                          bool
	Venue, Contact, Phone, Address string
}

// readEngineSettings reads the settings. A host error is returned (the
// caller fails open); a bad value falls back to the schema default and an
// unknown time zone to UTC.
func readEngineSettings() (engineSettings, error) {
	var raw struct {
		Timezone string `json:"timezone"`
		Window   *int   `json:"booking_window_days"`
		Cutoff   *int   `json:"cutoff_minutes"`
		PartyMax *int   `json:"party_max_online"`
		HoldMin  *int   `json:"hold_minutes"`
		Walkin   *int   `json:"walkin_default_pct"`
		Reminder *int   `json:"reminder_hours_before"`
		DietDays *int   `json:"retention_diet_days"`
		MaxHolds *int   `json:"max_unpaid_holds"`
		EnquiryM *int   `json:"retention_enquiry_months"`
		BookingM *int   `json:"retention_booking_months"`
		Venue    string `json:"venue_name"`
		Contact  string `json:"contact_email"`
		Phone    string `json:"phone"`
		Address  string `json:"address"`
		Currency string `json:"currency"`
		Cancel   *int   `json:"cancel_window_hours"`
		Promo    bool   `json:"allow_promotion_codes"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return engineSettings{}, err
	}
	s := engineSettings{
		Loc:           time.UTC,
		WindowDays:    clampInt(raw.Window, 1, 365, 60),
		CutoffMin:     clampInt(raw.Cutoff, 0, 10080, 120),
		PartyMax:      clampInt(raw.PartyMax, 1, 50, 8),
		HoldMin:       clampInt(raw.HoldMin, 2, 60, 10),
		WalkinPct:     clampInt(raw.Walkin, 0, 100, 0),
		ReminderHours: clampInt(raw.Reminder, 0, 168, 24),
		DietDays:      clampInt(raw.DietDays, 1, 365, 30),
		MaxHolds:      clampInt(raw.MaxHolds, 0, 1000, 0),
		EnquiryMonths: clampInt(raw.EnquiryM, 1, 120, 24),
		BookingMonths: clampInt(raw.BookingM, 1, 120, 24),
		Venue:         strings.TrimSpace(raw.Venue),
		Contact:       strings.TrimSpace(raw.Contact),
		Phone:         strings.TrimSpace(raw.Phone),
		Address:       strings.TrimSpace(raw.Address),
		Currency:      "EUR",
		CancelHours:   clampInt(raw.Cancel, 0, 720, 24),
		Promo:         raw.Promo,
	}
	if c := strings.ToUpper(strings.TrimSpace(raw.Currency)); currencyRe.MatchString(c) {
		s.Currency = c
	}
	if raw.Timezone != "" {
		if loc, err := time.LoadLocation(raw.Timezone); err == nil {
			s.Loc = loc
		}
	}
	return s, nil
}

// clampInt is *v when it lies in lo..hi, else def.
func clampInt(v *int, lo, hi, def int) int {
	if v == nil || *v < lo || *v > hi {
		return def
	}
	return *v
}
