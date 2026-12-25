package main

import (
	"crypto/sha256"
	"encoding/hex"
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

// icsFormat is part of the agenda.ics ETag: bump it whenever the output of
// writeCalendar changes, or clients keep a stale body across releases.
const icsFormat = "1"

// icsMemo is the last agenda.ics body built on this instance, by key.
var icsMemo struct{ key, body string }

// feedTag is the strong ETag of agenda.ics for a data version and a time zone.
// It is derived from the version, not from the body, so every instance agrees
// without building the file.
func feedTag(version, zone string) string {
	sum := sha256.Sum256([]byte(icsFormat + "|" + version + "|" + zone))
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// etagMatches implements If-None-Match for a GET: "*" matches, so does any
// entry of a comma-separated list that equals tag once a W/ prefix is dropped.
func etagMatches(header, tag string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "*" || strings.TrimPrefix(part, "W/") == tag {
			return true
		}
	}
	return false
}

// serveAgendaICS is every scheduled session, breaks included, as one calendar.
// A request whose If-None-Match names the current data version gets a 304
// without the schedule being read; the body of the last build is kept while the
// version holds. When the version cannot be read the file is served without a
// tag.
func serveAgendaICS(r sdk.HTTPRequest) sdk.HTTPResponse {
	s := loadSettings()
	zone := s.location().String()
	if v := scheduleVersion(); v != "" {
		tag := feedTag(v, zone)
		if etagMatches(headerValue(r.Headers, "If-None-Match"), tag) {
			return sdk.HTTPResponse{Status: http.StatusNotModified, Headers: map[string]string{"ETag": tag, "Cache-Control": "public, max-age=300"}}
		}
	}
	rows, _, ver, err := loadScheduleV()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	var body string
	key := ver + "|" + zone
	if ver != "" && icsMemo.key == key {
		body = icsMemo.body
	} else {
		body = writeCalendar(pickLocale(rows, ""), s.location(), time.Now())
		if ver != "" {
			icsMemo.key, icsMemo.body = key, body
		}
	}
	res := calendarReply(body, "agenda.ics")
	if ver != "" {
		res.Headers["ETag"] = feedTag(ver, zone)
	}
	return res
}

// loadSessionBySlug reads one scheduled row by its slug. It keeps the
// translation agenda.ics keeps (see pickLocale), so both files carry the same
// UID for a session.
func loadSessionBySlug(slug string) (publicRow, bool, error) {
	rows, _, err := loadSchedule()
	if err != nil {
		return publicRow{}, false, err
	}
	for _, r := range pickLocale(rows, "") {
		if r.Slug == slug {
			return r, true, nil
		}
	}
	return publicRow{}, false, nil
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
