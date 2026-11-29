package main

import (
	"encoding/json"
	"errors"
	"testing"
)

// withSettings fakes settings.get with raw JSON, or a host error.
func withSettings(t *testing.T, raw string, hostErr error) {
	t.Helper()
	old := callHost
	t.Cleanup(func() { callHost = old })
	callHost = func(fn string, _, out any) error {
		if fn != "settings.get" {
			t.Fatalf("unexpected host call %q", fn)
		}
		if hostErr != nil {
			return hostErr
		}
		return json.Unmarshal([]byte(raw), out)
	}
}

func TestSettingsRanges(t *testing.T) {
	cases := []struct {
		name, raw string
		check     func(settings) bool
	}{
		{"hold 0", `{"hold_minutes":0}`, func(s settings) bool { return s.HoldMinutes == 30 }},
		{"hold 4", `{"hold_minutes":4}`, func(s settings) bool { return s.HoldMinutes == 30 }},
		{"hold 121", `{"hold_minutes":121}`, func(s settings) bool { return s.HoldMinutes == 30 }},
		{"hold 60", `{"hold_minutes":60}`, func(s settings) bool { return s.HoldMinutes == 60 }},
		{"retention 10", `{"retention_booking_days":10}`, func(s settings) bool { return s.RetentionBookingDays == 1095 }},
		{"retention 365", `{"retention_booking_days":365}`, func(s settings) bool { return s.RetentionBookingDays == 365 }},
		{"currency lower", `{"currency":"eur"}`, func(s settings) bool { return s.Currency == "EUR" }},
		{"currency CHF", `{"currency":"CHF"}`, func(s settings) bool { return s.Currency == "CHF" }},
		{"collect empty", `{"city_tax_collect":""}`, func(s settings) bool { return s.CityTaxCollect == "hotel" }},
		{"collect bank", `{"city_tax_collect":"bank"}`, func(s settings) bool { return s.CityTaxCollect == "hotel" }},
		{"collect online", `{"city_tax_collect":"online"}`, func(s settings) bool { return s.CityTaxCollect == "online" }},
		{"tax missing flag", `{}`, func(s settings) bool { return s.PricesIncludeTax }},
		{"tax flag false", `{"prices_include_tax":false}`, func(s settings) bool { return !s.PricesIncludeTax }},
		{"city nights 0", `{"city_tax_max_nights":0}`, func(s settings) bool { return s.CityTaxMaxNights == 7 }},
		{"free age 17", `{"child_free_under_age":17}`, func(s settings) bool { return s.ChildFreeUnderAge == 17 }},
		{"free age 0", `{"child_free_under_age":0}`, func(s settings) bool { return s.ChildFreeUnderAge == 0 }},
		{"tax 101", `{"tax_percent":101}`, func(s settings) bool { return s.TaxPercent == 0 }},
		{"tax 19", `{"tax_percent":19}`, func(s settings) bool { return s.TaxPercent == 19 }},
		{"clock bad", `{"checkin_from":"25:00","checkout_by":"9:00"}`, func(s settings) bool { return s.CheckinFrom == "15:00" && s.CheckoutBy == "11:00" }},
		{"clock ok", `{"checkin_from":"14:30","checkout_by":"10:00"}`, func(s settings) bool { return s.CheckinFrom == "14:30" && s.CheckoutBy == "10:00" }},
		{"pay at hotel", `{"allow_pay_at_hotel":true}`, func(s settings) bool { return s.AllowPayAtHotel }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withSettings(t, c.raw, nil)
			s, err := loadSettings()
			if err != nil {
				t.Fatal(err)
			}
			if !c.check(s) {
				t.Fatalf("settings = %+v", s)
			}
		})
	}
}

func TestSettingsHostErrorGivesDefaults(t *testing.T) {
	withSettings(t, "", errors.New("host down"))
	s, err := loadSettings()
	if err != nil {
		t.Fatalf("loadSettings failed: %v", err)
	}
	if s != defaultSettings() || !s.PricesIncludeTax || s.HoldMinutes != 30 {
		t.Fatalf("settings = %+v", s)
	}
}
