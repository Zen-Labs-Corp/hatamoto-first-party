package main

import (
	"encoding/json"

	"hatamoto.dev/sdk"
)

// checkinSettings is the flow's settings plus the check-in keys.
type checkinSettings struct {
	Flow          flowSettings
	Preset        string
	DaysBefore    int
	RetentionDays int
	ArrivalNotes  string
	DEForeignOnly bool
}

const maxArrivalNotes = 1000

// checkinOnly is the part of the settings document only check-in reads.
// Pointers tell a missing key from zero.
type checkinOnly struct {
	Preset        string `json:"checkin_preset"`
	DaysBefore    *int   `json:"checkin_days_before"`
	RetentionDays *int   `json:"retention_id_days"`
	ArrivalNotes  string `json:"arrival_notes"`
	DEForeignOnly *bool  `json:"de_foreign_only"`
}

func defaultCheckinSettings(f flowSettings) checkinSettings {
	return checkinSettings{Flow: f, Preset: "off", DaysBefore: 3, RetentionDays: 30, DEForeignOnly: true}
}

// loadCheckinSettings reads the flow settings and the check-in keys. It never
// fails: a bad value falls back to its default. ok is false when the host did
// not answer, for hooks that then leave the page alone.
func loadCheckinSettings() (checkinSettings, bool) {
	f, ok := readFlowSettings()
	s := defaultCheckinSettings(f)
	if !ok {
		return s, false
	}
	var raw json.RawMessage
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return s, false
	}
	var o checkinOnly
	if json.Unmarshal(raw, &o) != nil {
		return s, true
	}
	if validPresetCode(o.Preset) {
		s.Preset = o.Preset
	}
	if o.DaysBefore != nil && *o.DaysBefore >= 0 && *o.DaysBefore <= 30 {
		s.DaysBefore = *o.DaysBefore
	}
	if o.RetentionDays != nil && *o.RetentionDays >= 1 && *o.RetentionDays <= 1825 {
		s.RetentionDays = *o.RetentionDays
	}
	s.ArrivalNotes = capRunes(o.ArrivalNotes, maxArrivalNotes)
	if o.DEForeignOnly != nil {
		s.DEForeignOnly = *o.DEForeignOnly
	}
	return s, true
}

// validPresetCode reports whether code is a preset the settings may name.
func validPresetCode(code string) bool {
	switch code {
	case "off", "basic", "es", "it", "de", "pt":
		return true
	}
	return false
}
