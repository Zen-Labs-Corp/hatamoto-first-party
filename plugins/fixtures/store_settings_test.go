package main

import (
	"encoding/json"
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func TestSiteLocation(t *testing.T) {
	tests := []struct {
		name     string
		tz       string
		siteTZ   string
		siteErr  error
		wantName string
	}{
		{"setting wins", "Europe/Paris", "Europe/London", nil, "Europe/Paris"},
		{"site zone", "", "Europe/London", nil, "Europe/London"},
		{"site refuses", "", "", &sdk.HostError{Code: "phase_denied"}, "UTC"},
		{"bad setting uses site", "Not/AZone", "Europe/London", nil, "Europe/London"},
		{"bad setting, no site", "Not/AZone", "", &sdk.HostError{Code: "phase_denied"}, "UTC"},
		{"bad site zone", "", "Not/AZone", nil, "UTC"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			warned := 0
			callHost = func(fn string, _, out any) error {
				switch fn {
				case sdk.FnSiteInfo:
					if tt.siteErr != nil {
						return tt.siteErr
					}
					raw, _ := json.Marshal(sdk.SiteInfo{TimeZone: tt.siteTZ})
					return json.Unmarshal(raw, out)
				case sdk.FnLog:
					warned++
					return nil
				}
				t.Fatalf("unexpected host call %q", fn)
				return nil
			}
			loc, name := siteLocation(settings{Timezone: tt.tz})
			if name != tt.wantName || loc.String() != tt.wantName {
				t.Fatalf("got %q / %q, want %q", name, loc, tt.wantName)
			}
			if wantWarn := tt.tz == "Not/AZone"; (warned == 1) != wantWarn {
				t.Fatalf("warnings %d", warned)
			}
		})
	}
}

func TestLoadSettings(t *testing.T) {
	callHost = func(fn string, _, _ any) error { return errors.New("boom") }
	if s := loadSettings(); s.DefaultDurationMinutes != 105 || s.Timezone != "" {
		t.Fatalf("settings %+v", s)
	}
	callHost = func(fn string, _, out any) error {
		return json.Unmarshal([]byte(`{"timezone":"Europe/Paris","default_duration_minutes":90}`), out)
	}
	if s := loadSettings(); s.DefaultDurationMinutes != 90 || s.Timezone != "Europe/Paris" {
		t.Fatalf("settings %+v", s)
	}
}
