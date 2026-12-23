package main

import (
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func TestSiteZone(t *testing.T) {
	cases := []struct {
		name   string
		answer string
		err    error
		tz     string
		fb     bool
	}{
		{"ok", `{"time_zone":"Europe/Berlin"}`, nil, "Europe/Berlin", false},
		{"denied", ``, &sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "no"}, "UTC", true},
		{"empty", `{"time_zone":""}`, nil, "UTC", true},
		{"bad name", `{"time_zone":"x'; drop"}`, nil, "UTC", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			orig := callHost
			t.Cleanup(func() { callHost = orig })
			callHost = func(fn string, args, out any) error {
				if fn != sdk.FnSiteInfo {
					t.Errorf("unexpected host call %q", fn)
					return nil
				}
				if c.err != nil {
					return c.err
				}
				return jsonInto(c.answer, out)
			}
			if tz, fb := siteZone(); tz != c.tz || fb != c.fb {
				t.Errorf("siteZone = %q %v, want %q %v", tz, fb, c.tz, c.fb)
			}
		})
	}
}

// Only the database refusing the zone name falls back to UTC; a timeout or an
// unavailable database is not a zone error.
func TestZoneRefusedOnlyForAZoneName(t *testing.T) {
	zone := &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: time zone "Mars/Base" not recognized`}
	for err, want := range map[error]bool{
		zone: true,
		&sdk.HostError{Code: sdk.ErrTimeout, Message: "database: canceling statement"}:    false,
		&sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: syntax error"}:   false,
		&sdk.HostError{Code: sdk.ErrUnavailable, Message: "time zone lookup unavailable"}: false,
		errors.New("time zone"): false,
	} {
		if got := zoneRefused(err); got != want {
			t.Errorf("%v: %v, want %v", err, got, want)
		}
	}
}
