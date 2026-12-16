package main

import (
	"math"
	"regexp"
	"time"
	_ "time/tzdata"

	"hatamoto.dev/sdk"
)

const (
	statsTTL      = 5 * time.Second
	statsCacheMax = 64
	maxGoalMinor  = int64(1e12)
)

// stats is what a goal bar shows for one designation.
type stats struct {
	Currency    string
	RaisedMinor int64
	Donors      int64
	GoalMinor   int64  // 0 when the entry has no goal_amount of at least 1
	EndsOn      string // "2006-01-02" or ""
}

// statsSQL sums paid gifts minus refunds to one designation, in the settings
// currency $3 only. A gift with no donor (offline or anonymised) counts as one
// donor.
const statsSQL = `SELECT jsonb_build_object('raised', COALESCE(sum(amount_minor - refunded_minor), 0),
 'donors', count(DISTINCT donor_id) + count(*) FILTER (WHERE donor_id IS NULL))
FROM gifts WHERE status IN ('paid', 'refunded') AND currency = $3::text
 AND designation_kind = $1::text AND designation_ref = $2::text`

type statsEntry struct {
	st stats
	at time.Time
}

// statsCache keeps each answer for statsTTL, so the funcs of one progress bar
// share one lookup in a warm instance.
var statsCache = map[string]statsEntry{}

// queryStats runs statsSQL for d, with no cache. attrs are the entry's
// attributes (nil for a fund).
func queryStats(s settings, d designation, attrs map[string]any) (stats, bool) {
	var r struct {
		Raised int64 `json:"raised"`
		Donors int64 `json:"donors"`
	}
	if err := dbJSON(statsSQL, &r, d.Kind, d.Ref, s.Currency); err != nil {
		logStep("stats", err)
		return stats{}, false
	}
	return stats{Currency: s.Currency, RaisedMinor: r.Raised, Donors: r.Donors,
		GoalMinor: goalMinor(attrs, s.Currency), EndsOn: endsOn(attrs)}, true
}

// designationStats resolves arg (an entry id, an entry path or "fund:<slug>";
// "" is refused) and returns its figures, cached for statsTTL.
func designationStats(arg string) (stats, bool) {
	if arg == "" {
		return stats{}, false
	}
	if e, ok := statsCache[arg]; ok && now().Sub(e.at) < statsTTL {
		return e.st, true
	}
	s, ok := loadSettings()
	if !ok {
		return stats{}, false
	}
	d, attrs, ok := resolveEntry(s, arg)
	if !ok {
		return stats{}, false
	}
	st, ok := queryStats(s, d, attrs)
	if !ok {
		return stats{}, false
	}
	if len(statsCache) >= statsCacheMax {
		statsCache = map[string]statsEntry{}
	}
	statsCache[arg] = statsEntry{st, now()}
	return st, true
}

// goalMinor reads goal_amount (a number of whole currency units, at least 1)
// as minor units, capped.
func goalMinor(attrs map[string]any, cur string) int64 {
	v, ok := attrs["goal_amount"].(float64)
	if !ok || v < 1 || v > float64(maxGoalMinor) {
		return 0
	}
	m := int64(math.Round(v))
	for i := 0; i < currencyExp(cur); i++ {
		m *= 10
	}
	return min(m, maxGoalMinor)
}

// endsOn reads goal_ends_on: the first 10 characters must be a date.
func endsOn(attrs map[string]any) string {
	v, _ := attrs["goal_ends_on"].(string)
	if len(v) < len(dateInput) {
		return ""
	}
	if _, err := time.Parse(dateInput, v[:len(dateInput)]); err != nil {
		return ""
	}
	return v[:len(dateInput)]
}

// daysLeft is the whole days from today's date to end, never negative. It is
// false when there is no end date.
func daysLeft(end string, today time.Time) (int, bool) {
	e, err := time.Parse(dateInput, end)
	if err != nil {
		return 0, false
	}
	t := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	return max(0, int(e.Sub(t).Hours()/24)), true
}

var zoneRe = regexp.MustCompile(`^[A-Za-z0-9_+/-]{1,64}$`)

// siteToday is the current time in the site time zone, in UTC when site.info
// or the zone name is refused.
func siteToday() time.Time {
	loc := time.UTC
	var info sdk.SiteInfo
	if err := callHost(sdk.FnSiteInfo, struct{}{}, &info); err == nil && zoneRe.MatchString(info.TimeZone) {
		if l, err := time.LoadLocation(info.TimeZone); err == nil {
			loc = l
		}
	}
	return now().In(loc)
}
