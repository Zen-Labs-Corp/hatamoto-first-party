package main

import (
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() { publicTable["GET /calendar/{file}"] = serveCalendar }

const (
	feedPast  = 30 * 24 * time.Hour
	feedAhead = 365 * 24 * time.Hour
	feedMax   = 500
)

// teamInfoSQL counts the sides of a team entry and names it.
const teamInfoSQL = `SELECT jsonb_build_object('sides', count(*), 'name', COALESCE(max(NULLIF(team_name, '')), max(name), '')) ` +
	`FROM fx_sides WHERE team_slug = $1`

// allFeedOn reads the all_feed setting; an unset or unreadable one is on.
func allFeedOn() bool {
	var s struct {
		AllFeed *bool `json:"all_feed"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &s); err != nil || s.AllFeed == nil {
		return true
	}
	return *s.AllFeed
}

// serveCalendar is GET /calendar/{file}: <team slug>.ics or all.ics. It is
// public and reads no cookie. A side that is not ours has no feed.
func serveCalendar(r sdk.HTTPRequest) sdk.HTTPResponse {
	name, ok := strings.CutSuffix(r.PathValues["file"], ".ics")
	if !ok || (name != "all" && !teamSlugRe.MatchString(name)) {
		return notFound()
	}
	f := matchFilter{Mode: modeAny, From: now().Add(-feedPast), To: now().Add(feedAhead), Limit: feedMax, Ours: true}
	title := "Fixtures"
	if name == "all" {
		if !allFeedOn() {
			return notFound()
		}
	} else {
		var info struct {
			Sides int    `json:"sides"`
			Name  string `json:"name"`
		}
		if err := dbJSON(teamInfoSQL, &info, name); err != nil {
			logWarn("fixtures: calendar team: " + hostCode(err))
			return unavailable()
		}
		if info.Sides == 0 {
			return notFound()
		}
		f.Team, title = name, info.Name
	}
	rows, _, err := loadMatches(f)
	if err != nil {
		logWarn("fixtures: calendar rows: " + hostCode(err))
		return unavailable()
	}
	dur := time.Duration(loadSettings().DefaultDurationMinutes) * time.Minute
	return sdk.HTTPResponse{
		Status: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":        "text/calendar; charset=utf-8",
			"Content-Disposition": `inline; filename="` + name + `.ics"`,
			"Cache-Control":       "public, max-age=900",
		},
		Body: writeFeed(title, rows, now(), dur),
	}
}
