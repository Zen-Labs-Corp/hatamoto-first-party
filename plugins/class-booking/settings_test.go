package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestSettingsDefaults(t *testing.T) {
	h := newFakeHost(t)
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.Timezone != "UTC" || s.Loc != time.UTC || !s.tzIsDefault() || s.BookingOpensDays != 14 ||
		s.Currency != "EUR" || s.LabelCustomer != "Client" || s.horizonDays() != 21 {
		t.Errorf("defaults = %+v", s)
	}
	h.settings = `{"studio_name":"Flow","booking_opens_days":30,"label_customer":"Member"}`
	s, _ = loadSettings()
	if s.StudioName != "Flow" || s.BookingOpensDays != 30 || s.LabelCustomer != "Member" || s.horizonDays() != 37 {
		t.Errorf("settings = %+v", s)
	}
}

func TestSettingsBadValuesFallBack(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"booking_opens_days":"many"}`
	if s, _ := loadSettings(); s.BookingOpensDays != 14 {
		t.Errorf("wrong type: days = %d", s.BookingOpensDays)
	}
	h.settings = `{"booking_opens_days":500}`
	if s, _ := loadSettings(); s.BookingOpensDays != 14 {
		t.Errorf("out of range: days = %d", s.BookingOpensDays)
	}
}

func TestSettingsTimezone(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Berlin"}`
	s, _ := loadSettings()
	if s.Loc.String() != "Europe/Berlin" || s.tzIsDefault() {
		t.Errorf("Europe/Berlin: loc %v default %v", s.Loc, s.tzIsDefault())
	}
	for _, tz := range []string{"", "Mars/Base", "UTC"} {
		h.settings = `{"timezone":"` + tz + `"}`
		s, _ := loadSettings()
		if s.Loc != time.UTC || !s.tzIsDefault() {
			t.Errorf("timezone %q: loc %v default %v, want UTC and default", tz, s.Loc, s.tzIsDefault())
		}
	}
}

// TestTZDataEmbedded: the wasm module has no zoneinfo files, so the build must
// embed them.
func TestTZDataEmbedded(t *testing.T) {
	raw, err := os.ReadFile("settings.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `_ "time/tzdata"`) {
		t.Error(`settings.go must import _ "time/tzdata"`)
	}
}
