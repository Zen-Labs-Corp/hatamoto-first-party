package main

import (
	"regexp"

	"hatamoto.dev/sdk"
)

// zoneName is the shape of an IANA zone name; anything else is not trusted.
var zoneName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-/]{0,63}$`)

// siteZone is the site time zone from site.info (any hook since SDK 0.32). A host
// that refuses (phase_denied on older cores), an error, or an empty or odd name
// gives UTC and fallback=true. All zone math runs in SQL (AT TIME ZONE), so the
// module carries no zone database. The host caches the answer, so nothing is kept here.
func siteZone() (tz string, fallback bool) {
	var info struct {
		TimeZone string `json:"time_zone"`
	}
	if err := callHost(sdk.FnSiteInfo, map[string]any{}, &info); err != nil || !zoneName.MatchString(info.TimeZone) {
		return "UTC", true
	}
	return info.TimeZone, false
}

// zoneJSON runs a dbJSON statement whose last argument ($N after args) is the zone.
// When the database refuses the zone name, it runs once more with UTC and reports
// the fallback.
func zoneJSON(sql string, out any, tz string, args ...any) (fallback bool, err error) {
	err = dbJSON(sql, out, append(args[:len(args):len(args)], tz)...)
	if err == nil || tz == "UTC" {
		return false, err
	}
	return true, dbJSON(sql, out, append(args[:len(args):len(args)], "UTC")...)
}
