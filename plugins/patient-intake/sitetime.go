package main

import (
	"strings"
	"time"
	_ "time/tzdata" // the guest has no zone database of its own

	"hatamoto.dev/sdk"
)

// siteInfo reads site.info. Tests replace it.
var siteInfo = func() (sdk.SiteInfo, error) {
	var info sdk.SiteInfo
	err := callHost(sdk.FnSiteInfo, map[string]any{}, &info)
	return info, err
}

// siteLocation is the site time zone; UTC on any error, so a host that does
// not answer never fails the caller.
func siteLocation() *time.Location {
	info, err := siteInfo()
	if err != nil {
		return time.UTC
	}
	loc, err := time.LoadLocation(info.TimeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// siteTitle is the site title, "" on any error.
func siteTitle() string {
	info, err := siteInfo()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(info.Title)
}

// whenText formats t in loc as "Tue 14 Jan 10:00".
func whenText(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("Mon 2 Jan 15:04")
}

// shortName shortens a full name to the first initial and the last word:
// "Jane Q. Smith" -> "J. Smith". One word stays as it is.
func shortName(full string) string {
	w := strings.Fields(full)
	switch len(w) {
	case 0:
		return ""
	case 1:
		return w[0]
	}
	first := []rune(w[0])
	return strings.ToUpper(string(first[0])) + ". " + w[len(w)-1]
}
