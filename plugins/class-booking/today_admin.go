package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/today", serveToday) }

// todaySQL is the sessions that start in [$1, $2), earliest first, with their
// room and counts. It carries no customer data: the roster is its own route.
const todaySQL = `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.starts_at, x.id), '[]'::jsonb) FROM (
 SELECT s.id, s.kind, s.rule_id, s.class_id, s.class_name, s.instructor_id, s.instructor_name, s.room_id, rm.name AS room_name,
   s.starts_at, s.ends_at, s.capacity, s.status, s.detached, s.rule_changed, s.class_missing, s.instructor_missing,
   ` + takenExpr + ` AS booked,
   (SELECT count(*) FROM cb_waitlist w WHERE w.session_id = s.id) AS waitlist
 FROM cb_sessions s JOIN cb_rooms rm ON rm.id = s.room_id
 WHERE s.kind IN ('class', 'day') AND s.starts_at >= $1::timestamptz AND s.starts_at < $2::timestamptz
 ORDER BY s.starts_at, s.id LIMIT 100) x`

// serveToday is GET /admin/today?day=YYYY-MM-DD: the classes and desk days of one local day
// (today by default) for the Front desk tab, with the days before and after.
func serveToday(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logStep("today settings", err)
		return unavailable()
	}
	n := now().In(s.Loc)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	day := today
	if q := r.Query["day"]; len(q) > 0 && q[0] != "" {
		d, ok := validDay(q[0])
		if !ok {
			return failReply(http.StatusBadRequest, "day is YYYY-MM-DD")
		}
		day = d
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, s.Loc)
	to := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, s.Loc)
	var sessions []sessionDetail
	if err := dbJSON(todaySQL, &sessions, instant(from), instant(to)); err != nil {
		logStep("today", err)
		return unavailable()
	}
	if sessions == nil {
		sessions = []sessionDetail{}
	}
	for i := range sessions {
		l, e := sessions[i].StartsAt.In(s.Loc), sessions[i].EndsAt.In(s.Loc)
		sessions[i].Date, sessions[i].Start, sessions[i].End = l.Format(dayLayout), l.Format("15:04"), e.Format("15:04")
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "day": day.Format(dayLayout), "prev": day.AddDate(0, 0, -1).Format(dayLayout),
		"next": day.AddDate(0, 0, 1).Format(dayLayout), "today": today.Format(dayLayout),
		"timezone": s.Loc.String(), "sessions": sessions,
	})
}
