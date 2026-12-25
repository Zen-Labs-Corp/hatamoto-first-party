package main

import (
	"encoding/json"
	"errors"
	"testing"

	"hatamoto.dev/sdk"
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
		{"max stay missing", `{}`, func(s settings) bool { return s.MaxStayNights == 0 }},
		{"max stay 45", `{"max_stay_nights":45}`, func(s settings) bool { return s.MaxStayNights == 45 }},
		{"max stay 90", `{"max_stay_nights":90}`, func(s settings) bool { return s.MaxStayNights == 90 }},
		{"max stay 91", `{"max_stay_nights":91}`, func(s settings) bool { return s.MaxStayNights == 0 }},
		{"max stay -1", `{"max_stay_nights":-1}`, func(s settings) bool { return s.MaxStayNights == 0 }},
		{"guide days default", `{}`, func(s settings) bool { return s.GuideDaysBefore == 7 }},
		{"guide days 0", `{"guide_days_before":0}`, func(s settings) bool { return s.GuideDaysBefore == 0 }},
		{"guide days 30", `{"guide_days_before":30}`, func(s settings) bool { return s.GuideDaysBefore == 30 }},
		{"guide days 31", `{"guide_days_before":31}`, func(s settings) bool { return s.GuideDaysBefore == 7 }},
		{"guide days -1", `{"guide_days_before":-1}`, func(s settings) bool { return s.GuideDaysBefore == 7 }},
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

func TestSettingsHostErrorIsReturned(t *testing.T) {
	hostErr := errors.New("host down")
	withSettings(t, "", hostErr)
	if _, err := loadSettings(); !errors.Is(err, hostErr) {
		t.Fatalf("loadSettings err = %v", err)
	}
}

func TestSettingsNullKeepsDefaults(t *testing.T) {
	withSettings(t, "null", nil)
	s, err := loadSettings()
	if err != nil || s != defaultSettings() {
		t.Fatalf("settings = %+v, %v", s, err)
	}
}

func TestMoneyPathsRefuseWithoutSettings(t *testing.T) {
	h := newFakeHost(t)
	inner := callHost
	hostErr := &sdk.HostError{Code: sdk.ErrCapabilityDenied, Message: "denied"}
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return hostErr
		}
		return inner(fn, args, out)
	}
	h.answer = func(call) (string, error) { return availCell("2"), nil }
	if got, err := availability(availQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-13", Adults: 2}); !errors.Is(err, hostErr) || got != nil {
		t.Errorf("availability = %+v, %v", got, err)
	}
	if res, err := hold(holdReq()); !errors.Is(err, hostErr) || res.Status == "held" {
		t.Errorf("hold = %+v, %v", res, err)
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d db calls, want none", n)
	}
}
