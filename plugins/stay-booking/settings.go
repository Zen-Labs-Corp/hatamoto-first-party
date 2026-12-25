package main

import "encoding/json"

// settings is the subset of the plugin settings the booking logic reads. The
// Stripe keys are not read here and never logged.
type settings struct {
	HotelName            string `json:"hotel_name"`
	Currency             string `json:"currency"`
	CheckinFrom          string `json:"checkin_from"`
	CheckoutBy           string `json:"checkout_by"`
	TaxPercent           int64  `json:"tax_percent"`
	PricesIncludeTax     bool   `json:"prices_include_tax"`
	CityTaxCents         int64  `json:"city_tax_cents"`
	CityTaxMaxNights     int64  `json:"city_tax_max_nights"`
	CityTaxCollect       string `json:"city_tax_collect"`
	ChildFreeUnderAge    int64  `json:"child_free_under_age"`
	HoldMinutes          int64  `json:"hold_minutes"`
	RetentionBookingDays int64  `json:"retention_booking_days"`
	AllowPayAtHotel      bool   `json:"allow_pay_at_hotel"`
	// MaxUnpaidHolds caps the live unpaid held bookings of the site; 0 is
	// three times the active units.
	MaxUnpaidHolds int64 `json:"max_unpaid_holds"`
	// MaxHotelPayPerEmail caps the pay at hotel confirmations of one email
	// address per day.
	MaxHotelPayPerEmail int64 `json:"max_pay_at_hotel_per_email"`
	// MaxStayNights is the longest stay in nights; 0 is per kind (30 for a
	// room, 90 for a whole home).
	MaxStayNights int64 `json:"max_stay_nights"`
	// GuideDaysBefore is how many days before arrival a whole-home guest sees
	// the private arrival details; 0 is the arrival day only.
	GuideDaysBefore int64 `json:"guide_days_before"`
}

// UnmarshalJSON starts from the defaults so a missing key keeps its default
// (prices_include_tax is true unless set), then clamps what was read.
func (s *settings) UnmarshalJSON(b []byte) error {
	type plain settings
	p := plain(defaultSettings())
	err := json.Unmarshal(b, &p)
	*s = settings(p)
	s.normalize()
	return err
}

func defaultSettings() settings {
	return settings{
		Currency: "EUR", CheckinFrom: "15:00", CheckoutBy: "11:00",
		PricesIncludeTax: true, CityTaxMaxNights: 7, CityTaxCollect: "hotel",
		ChildFreeUnderAge: 4, HoldMinutes: 30, RetentionBookingDays: 1095, MaxHotelPayPerEmail: 3, GuideDaysBefore: 7,
	}
}

// loadSettings returns the host error. Money paths (availability, hold) must
// not quote from defaults; hooks and cron do not call it and keep working.
func loadSettings() (settings, error) {
	s := defaultSettings()
	if err := callHost("settings.get", struct{}{}, &s); err != nil {
		return settings{}, err
	}
	return s, nil
}

// normalize replaces an out-of-range or malformed value by its default. It
// never fails.
func (s *settings) normalize() {
	d := defaultSettings()
	if len(s.Currency) != 3 || !isUpperASCII(s.Currency) {
		s.Currency = d.Currency
	}
	if !validClock(s.CheckinFrom) {
		s.CheckinFrom = d.CheckinFrom
	}
	if !validClock(s.CheckoutBy) {
		s.CheckoutBy = d.CheckoutBy
	}
	s.TaxPercent = clamp(s.TaxPercent, 0, 100, d.TaxPercent)
	s.CityTaxCents = clamp(s.CityTaxCents, 0, 100000, d.CityTaxCents)
	s.CityTaxMaxNights = clamp(s.CityTaxMaxNights, 1, 365, d.CityTaxMaxNights)
	if s.CityTaxCollect != "hotel" && s.CityTaxCollect != "online" {
		s.CityTaxCollect = d.CityTaxCollect
	}
	s.ChildFreeUnderAge = clamp(s.ChildFreeUnderAge, 0, 17, d.ChildFreeUnderAge)
	s.HoldMinutes = clamp(s.HoldMinutes, 5, 120, d.HoldMinutes)
	s.RetentionBookingDays = clamp(s.RetentionBookingDays, 365, 3650, d.RetentionBookingDays)
	s.MaxUnpaidHolds = clamp(s.MaxUnpaidHolds, 0, 1000, d.MaxUnpaidHolds)
	s.MaxHotelPayPerEmail = clamp(s.MaxHotelPayPerEmail, 1, 50, d.MaxHotelPayPerEmail)
	s.MaxStayNights = clamp(s.MaxStayNights, 0, 90, d.MaxStayNights)
	s.GuideDaysBefore = clamp(s.GuideDaysBefore, 0, 30, d.GuideDaysBefore)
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

func validClock(v string) bool {
	if len(v) != 5 || v[2] != ':' {
		return false
	}
	h, m := int(v[0]-'0')*10+int(v[1]-'0'), int(v[3]-'0')*10+int(v[4]-'0')
	for _, i := range []int{0, 1, 3, 4} {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return h <= 23 && m <= 59
}
