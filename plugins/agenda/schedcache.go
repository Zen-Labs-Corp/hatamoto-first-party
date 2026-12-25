package main

import "fmt"

// scheduleVersionSQL reads what moves when the public schedule changes: the
// count and newest updated_at of the session and of the speaker index (the
// schedule embeds speaker names and links). One round trip, one jsonb object.
const scheduleVersionSQL = `SELECT jsonb_build_object(
 'sc', (SELECT count(*) FROM idx_sessions), 'sm', (SELECT max(updated_at)::text FROM idx_sessions),
 'pc', (SELECT count(*) FROM idx_speakers), 'pm', (SELECT max(updated_at)::text FROM idx_speakers))`

// schedVersion is the decoded answer of scheduleVersionSQL.
type schedVersion struct {
	SC int    `json:"sc"`
	SM string `json:"sm"`
	PC int    `json:"pc"`
	PM string `json:"pm"`
}

// schedCache holds the decoded schedule for the life of the instance (like
// keyCache). It is never shared across instances; tests reset it.
var schedCache struct {
	version string
	rows    []publicRow
	capped  bool
}

// resetScheduleCache empties the schedule cache.
func resetScheduleCache() {
	schedCache.version, schedCache.rows, schedCache.capped = "", nil, false
}

// scheduleVersion answers the data version of the schedule, or "" when it
// cannot be read.
func scheduleVersion() string {
	var v schedVersion
	if err := dbJSON(scheduleVersionSQL, &v); err != nil {
		return ""
	}
	return fmt.Sprintf("%d|%s|%d|%s", v.SC, v.SM, v.PC, v.PM)
}

// loadScheduleV returns the schedule rows (READ-ONLY, shared between calls),
// whether they were capped, the version they belong to ("" when not cached)
// and the error. The version is read before the data, so a write in between
// leaves an old tag on new data, never a new tag on old data.
func loadScheduleV() ([]publicRow, bool, string, error) {
	ver := scheduleVersion()
	if ver != "" && ver == schedCache.version {
		return schedCache.rows, schedCache.capped, ver, nil
	}
	rows, capped, err := loadScheduleRows()
	if err != nil {
		return nil, false, "", err
	}
	if ver != "" {
		schedCache.version, schedCache.rows, schedCache.capped = ver, rows, capped
	}
	return rows, capped, ver, nil
}
