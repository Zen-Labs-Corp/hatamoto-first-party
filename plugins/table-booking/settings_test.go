package main

import (
	"strings"
	"testing"
)

// TestSettingsImportsTzdata: the wasm module has no zoneinfo files, so the
// build must embed them.
func TestSettingsImportsTzdata(t *testing.T) {
	if !strings.Contains(readFile(t, "settings.go"), `_ "time/tzdata"`) {
		t.Error(`settings.go must import _ "time/tzdata"`)
	}
}

func TestReadEngineSettingsDefaults(t *testing.T) {
	newFakeHost(t)
	s, err := readEngineSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.Loc.String() != "UTC" || s.WindowDays != 60 || s.CutoffMin != 120 || s.PartyMax != 8 || s.HoldMin != 10 ||
		s.WalkinPct != 0 || s.ReminderHours != 24 || s.DietDays != 30 || s.MaxHolds != 0 {
		t.Errorf("defaults = %+v", s)
	}
}

func TestReadEngineSettingsFallbacks(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Mars/Olympus","booking_window_days":9999,"cutoff_minutes":-5,"party_max_online":0,
"hold_minutes":1,"walkin_default_pct":101,"reminder_hours_before":169,"retention_diet_days":0,"max_unpaid_holds":1001,
"venue_name":"  Osteria Marea ","contact_email":" hello@example.com "}`
	s, err := readEngineSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.Loc.String() != "UTC" || s.WindowDays != 60 || s.CutoffMin != 120 || s.PartyMax != 8 || s.HoldMin != 10 ||
		s.WalkinPct != 0 || s.ReminderHours != 24 || s.DietDays != 30 || s.MaxHolds != 0 {
		t.Errorf("out of range values did not fall back: %+v", s)
	}
	if s.Venue != "Osteria Marea" || s.Contact != "hello@example.com" {
		t.Errorf("text settings = %q %q", s.Venue, s.Contact)
	}
	h.settings = `{"timezone":"Europe/Lisbon","cutoff_minutes":0,"reminder_hours_before":0,"party_max_online":50}`
	s, _ = readEngineSettings()
	if s.Loc.String() != "Europe/Lisbon" || s.CutoffMin != 0 || s.ReminderHours != 0 || s.PartyMax != 50 {
		t.Errorf("valid values changed: %+v", s)
	}
}

func TestEnquiryRetentionSetting(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct {
		settings string
		want     int
	}{
		{`{}`, 24},
		{`{"retention_enquiry_months":0}`, 24},
		{`{"retention_enquiry_months":121}`, 24},
		{`{"retention_enquiry_months":6}`, 6},
		{`{"retention_enquiry_months":120}`, 120},
	} {
		h.settings = c.settings
		if s, _ := readEngineSettings(); s.EnquiryMonths != c.want {
			t.Errorf("%s: EnquiryMonths = %d, want %d", c.settings, s.EnquiryMonths, c.want)
		}
	}
}

func TestPaymentSettingsClamped(t *testing.T) {
	h := newFakeHost(t)
	s, _ := readEngineSettings()
	if s.Currency != "EUR" || s.CancelHours != 24 || s.Promo {
		t.Errorf("defaults %+v", s)
	}
	h.settings = `{"currency":"jpy","cancel_window_hours":48,"allow_promotion_codes":true}`
	s, _ = readEngineSettings()
	if s.Currency != "JPY" || s.CancelHours != 48 || !s.Promo {
		t.Errorf("read %+v", s)
	}
	h.settings = `{"currency":"euro","cancel_window_hours":9999}`
	s, _ = readEngineSettings()
	if s.Currency != "EUR" || s.CancelHours != 24 {
		t.Errorf("bad values %+v", s)
	}
}

func TestBookingRetentionSetting(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct {
		settings string
		want     int
	}{
		{`{}`, 24},
		{`{"retention_booking_months":0}`, 24},
		{`{"retention_booking_months":121}`, 24},
		{`{"retention_booking_months":1}`, 1},
		{`{"retention_booking_months":120}`, 120},
	} {
		h.settings = c.settings
		if s, _ := readEngineSettings(); s.BookingMonths != c.want {
			t.Errorf("%s: BookingMonths = %d, want %d", c.settings, s.BookingMonths, c.want)
		}
	}
}
