package main

import (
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
