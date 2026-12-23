package main

import (
	"errors"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

// zoneName is the shape of an IANA zone name; anything else is not trusted.
var zoneName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-/]{0,63}$`)

// siteZone is the site time zone from site.info (any hook since SDK 0.32). A host
// that refuses (phase_denied on older cores), an error, or an empty or odd name
// gives UTC and fallback=true. All zone math runs in SQL (AT TIME ZONE), so the
// module carries no zone database. The host caches the answer, so nothing is kept here.
func siteZone() (tz string, fallback bool) {
	tz, why := siteZoneWhy()
	return tz, why != nil
}

// siteZoneWhy is siteZone with the reason for a fallback: the host error, or
// errBadZoneName for an empty or odd name. The reason is nil when tz is the site zone.
func siteZoneWhy() (tz string, why error) {
	var info struct {
		TimeZone string `json:"time_zone"`
	}
	if err := callHost(sdk.FnSiteInfo, map[string]any{}, &info); err != nil {
		return "UTC", err
	}
	if !zoneName.MatchString(info.TimeZone) {
		return "UTC", errBadZoneName
	}
	return info.TimeZone, nil
}

var errBadZoneName = errors.New("site time zone name not usable")

// zoneJSON runs a dbJSON statement whose last argument ($N after args) is the zone.
// When the database refuses the zone name (an invalid_argument that names the time
// zone), it runs once more with UTC and reports the fallback. A timeout or any other
// error is returned as it is, so a slow statement is not run twice.
func zoneJSON(sql string, out any, tz string, args ...any) (fallback bool, err error) {
	err = dbJSON(sql, out, append(args[:len(args):len(args)], tz)...)
	if err == nil || tz == "UTC" || !zoneRefused(err) {
		return false, err
	}
	return true, dbJSON(sql, out, append(args[:len(args):len(args)], "UTC")...)
}

// zoneRefused reports whether err is the database refusing the zone name.
func zoneRefused(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && strings.Contains(he.Message, "time zone")
}
