package main

import (
	"strings"
	"testing"
)

func TestCheckinSettingsDefaults(t *testing.T) {
	newFakeHost(t)
	s, ok := loadCheckinSettings()
	if !ok || s.Preset != "off" || s.DaysBefore != 3 || s.RetentionDays != 30 || s.ArrivalNotes != "" || !s.DEForeignOnly {
		t.Errorf("defaults = %+v ok %v", s, ok)
	}
}

func TestCheckinSettingsReadsValues(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"hotel_name":"Casa Albero","checkin_preset":"es","checkin_days_before":0,
		"retention_id_days":7,"arrival_notes":"Garage: Via Roma","de_foreign_only":false}`
	s, ok := loadCheckinSettings()
	if !ok || s.Preset != "es" || s.DaysBefore != 0 || s.RetentionDays != 7 ||
		s.ArrivalNotes != "Garage: Via Roma" || s.DEForeignOnly {
		t.Errorf("settings = %+v ok %v", s, ok)
	}
	if s.Flow.Base.HotelName != "Casa Albero" {
		t.Errorf("flow values not carried: %+v", s.Flow.Base)
	}
}

func TestCheckinSettingsBadValuesFallBack(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"checkin_preset":"fr","checkin_days_before":99,"retention_id_days":0,
		"arrival_notes":"` + strings.Repeat("n", 1500) + `"}`
	s, _ := loadCheckinSettings()
	if s.Preset != "off" || s.DaysBefore != 3 || s.RetentionDays != 30 {
		t.Errorf("bad values kept: %+v", s)
	}
	if len([]rune(s.ArrivalNotes)) != maxArrivalNotes {
		t.Errorf("notes length %d", len(s.ArrivalNotes))
	}
	h.settings = `{"retention_id_days":2000}`
	if s, _ := loadCheckinSettings(); s.RetentionDays != 30 {
		t.Errorf("retention 2000 kept: %d", s.RetentionDays)
	}
}

func TestCheckinSettingsHostError(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `not json`
	s, ok := loadCheckinSettings()
	if ok {
		t.Error("ok on a host that did not answer")
	}
	if s.Preset != "off" || s.DaysBefore != 3 || s.RetentionDays != 30 || !s.DEForeignOnly {
		t.Errorf("defaults lost: %+v", s)
	}
}
