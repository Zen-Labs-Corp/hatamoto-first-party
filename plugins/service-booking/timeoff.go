package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const maxTimeOffDays = 31

type timeOffRow struct {
	ID       int64  `json:"id"`
	StaffID  int64  `json:"staff_id"`
	FirstDay string `json:"first_day"`
	LastDay  string `json:"last_day"`
	Note     string `json:"note"`
}

// timeOffSQL: $1 'staff', $2 staff id, $3 start, $4 end, $5 note, $6 who.
var timeOffSQL = occupySQL(occupier{table: "sbk_time_off", seq: "sbk_time_off_id_seq", refCol: "time_off_id",
	cols: "staff_id", vals: "$2::bigint"})

const timeOffListSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', t.id, 'staff_id', t.staff_id, 'staff_name', t.name,
    'starts_at', t.starts_at, 'ends_at', t.ends_at, 'note', t.note) ORDER BY t.starts_at, t.id), '[]'::jsonb)
  FROM (SELECT o.*, s.name FROM sbk_time_off o JOIN sbk_staff s ON s.id = o.staff_id
    WHERE o.ends_at > now() AND ($1::bigint IS NULL OR o.staff_id = $1::bigint)
    ORDER BY o.starts_at, o.id LIMIT 200) t`

type timeOffView struct {
	ID        int64  `json:"id"`
	StaffID   int64  `json:"staff_id"`
	StaffName string `json:"staff_name"`
	FirstDay  string `json:"first_day"`
	LastDay   string `json:"last_day"`
	Note      string `json:"note"`
}

// serveTimeOffList is GET /admin/time-off for owner and editor: upcoming time
// off, of one person with ?staff_id= or of everyone, as local days.
func serveTimeOffList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var staff any
	if v := r.Query["staff_id"]; len(v) > 0 && v[0] != "" {
		id, err := strconv.ParseInt(v[0], 10, 64)
		if err != nil || id < 1 {
			return failReply(http.StatusBadRequest, "staff_id is a positive number")
		}
		staff = id
	}
	var rows []struct {
		ID       int64  `json:"id"`
		StaffID  int64  `json:"staff_id"`
		Name     string `json:"staff_name"`
		StartsAt string `json:"starts_at"`
		EndsAt   string `json:"ends_at"`
		Note     string `json:"note"`
	}
	if err := dbJSON(timeOffListSQL, &rows, staff); err != nil {
		return unavailable()
	}
	loc := loadSettings().Loc
	out := make([]timeOffView, 0, len(rows))
	for _, t := range rows {
		s, err1 := time.Parse(time.RFC3339, t.StartsAt)
		e, err2 := time.Parse(time.RFC3339, t.EndsAt)
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, timeOffView{t.ID, t.StaffID, t.Name, s.In(loc).Format(dateLayout),
			e.Add(-time.Nanosecond).In(loc).Format(dateLayout), t.Note})
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "time_off": out})
}

// serveTimeOffWrite is POST /admin/time-off for owner and editor: save adds
// whole days off for one person (to change it, delete and add again), delete
// removes an entry with its cells.
func serveTimeOffWrite(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	op, in, bad := readOp[timeOffRow](r)
	if bad != nil {
		return *bad
	}
	if op == "delete" {
		n, err := dbExecN(`WITH c AS (DELETE FROM sbk_cells WHERE time_off_id = $1) DELETE FROM sbk_time_off WHERE id = $1`, in.ID)
		switch {
		case err != nil:
			return unavailable()
		case n == 0:
			return failReply(http.StatusNotFound, "not found")
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	}
	note := strings.TrimSpace(in.Note)
	first, ok1 := parseDate(in.FirstDay)
	last, ok2 := parseDate(in.LastDay)
	switch {
	case in.ID != 0:
		return failReply(http.StatusBadRequest, "delete the entry and add it again to change it")
	case in.StaffID < 1:
		return failReply(http.StatusBadRequest, "pick a person")
	case !ok1 || !ok2:
		return failReply(http.StatusBadRequest, "days are YYYY-MM-DD")
	case last.Before(first):
		return failReply(http.StatusBadRequest, "the last day is not before the first")
	case int(last.Sub(first).Hours()/24)+1 > maxTimeOffDays:
		return failReply(http.StatusBadRequest, "time off is up to 31 days; add another entry for longer")
	case !validNote(note):
		return failReply(http.StatusBadRequest, "the note is up to 200 characters")
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return *bad
	}
	s := localInstant(first, 0, set.Loc).UTC()
	e := localInstant(last, 1440, set.Loc).UTC()
	return occupy(timeOffSQL, set, "staff", in.StaffID, s.Format(instantLayout), e.Format(instantLayout), note, r.User.ID)
}
