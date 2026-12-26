package main

import (
	"time"
	_ "time/tzdata" // wasip1 has no zoneinfo on disk

	"hatamoto.dev/sdk"
)

const defaultDurationMinutes = 105

type settings struct {
	Timezone               string `json:"timezone"`
	DefaultDurationMinutes int    `json:"default_duration_minutes"`
	MailFromName           string `json:"mail_from_name"`
}

// loadSettings reads the plugin settings. It never fails: an unreadable or
// zero value falls back to the defaults.
func loadSettings() settings {
	var s settings
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &s); err != nil {
		s = settings{}
	}
	if s.DefaultDurationMinutes < 1 {
		s.DefaultDurationMinutes = defaultDurationMinutes
	}
	return s
}

// siteLocation picks the plugin time zone: the setting, else the site time
// zone when the host answers (older hosts refuse outside a run), else UTC.
// Nothing is cached: settings change at runtime.
func siteLocation(s settings) (*time.Location, string) {
	if s.Timezone != "" {
		if loc, err := time.LoadLocation(s.Timezone); err == nil {
			return loc, s.Timezone
		}
		logWarn("fixtures: the time zone setting is not a known IANA name")
	}
	var info sdk.SiteInfo
	if err := callHost(sdk.FnSiteInfo, struct{}{}, &info); err == nil && info.TimeZone != "" {
		if loc, err := time.LoadLocation(info.TimeZone); err == nil {
			return loc, info.TimeZone
		}
	}
	return time.UTC, "UTC"
}
