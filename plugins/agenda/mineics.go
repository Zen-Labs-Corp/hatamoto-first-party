package main

import (
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	maxMineIDs  = 60
	maxMineBody = maxMineIDs * 40 // raw bytes of the ids value, dashed ids and separators included
	mineHelp    = "ids: up to 60 session ids, comma separated"
)

// serveMineICS is a visitor's starred sessions as one calendar. The ids come
// from the URL only; nothing is stored or logged. Unknown ids and breaks are
// skipped, so the file may hold no events.
func serveMineICS(q map[string][]string) sdk.HTTPResponse {
	v := q["ids"]
	if len(v) != 1 || v[0] == "" || len(v[0]) > maxMineBody {
		return plain(http.StatusBadRequest, mineHelp)
	}
	parts := strings.Split(v[0], ",")
	if len(parts) > maxMineIDs {
		return plain(http.StatusBadRequest, mineHelp)
	}
	want := map[string]bool{}
	for _, p := range parts {
		id := starID(strings.TrimSpace(p))
		if id == "" {
			return plain(http.StatusBadRequest, mineHelp)
		}
		want[id] = true
	}
	s := loadSettings()
	rows, _, err := loadSchedule()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	var picked []publicRow
	for _, r := range rows {
		if r.Kind != "break" && want[starID(r.EntryID)] {
			picked = append(picked, r)
		}
	}
	res := calendarReply(writeCalendar(picked, s.location(), time.Now()), "my-agenda.ics")
	res.Headers["Cache-Control"] = "no-store"
	return res
}
