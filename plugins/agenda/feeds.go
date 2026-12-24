package main

import (
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// calendarReply is a calendar file the browser can cache for five minutes.
func calendarReply(body, filename string) sdk.HTTPResponse {
	h := map[string]string{
		"Content-Type":  "text/calendar; charset=utf-8",
		"Cache-Control": "public, max-age=300",
	}
	if filename != "" {
		h["Content-Disposition"] = `inline; filename="` + filename + `"`
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: h, Body: body}
}

// serveAgendaICS is every scheduled session, breaks included, as one calendar.
func serveAgendaICS() sdk.HTTPResponse {
	s := loadSettings()
	rows, _, err := loadSchedule()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	return calendarReply(writeCalendar(pickLocale(rows, ""), s.location(), time.Now()), "agenda.ics")
}

// loadSessionBySlug reads one scheduled row by its slug.
func loadSessionBySlug(slug string) (publicRow, bool, error) {
	var rows []publicRow
	if err := dbJSON(scheduleQuery(` AND s.slug = $1`, ` ORDER BY s.locale LIMIT 1`), &rows, slug); err != nil {
		return publicRow{}, false, err
	}
	if len(rows) == 0 {
		return publicRow{}, false, nil
	}
	return rows[0], true, nil
}

// serveSessionICS is one session as a calendar; file is "<slug>.ics".
func serveSessionICS(file string) sdk.HTTPResponse {
	slug, ok := strings.CutSuffix(file, ".ics")
	if !ok || !slugRe.MatchString(slug) {
		return plain(http.StatusNotFound, "not found")
	}
	s := loadSettings()
	r, found, err := loadSessionBySlug(slug)
	switch {
	case err != nil:
		return plain(http.StatusServiceUnavailable, "unavailable")
	case !found:
		return plain(http.StatusNotFound, "not found")
	}
	return calendarReply(writeCalendar([]publicRow{r}, s.location(), time.Now()), slug+".ics")
}
