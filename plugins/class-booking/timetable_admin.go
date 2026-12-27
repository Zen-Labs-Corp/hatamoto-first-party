package main

import (
	"encoding/json"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/timetable", serveTimetable) }

// timetableSQL is the whole Timetable screen in one jsonb cell: $1 and $2 are
// the instants the week starts and ends. Each list is capped.
const timetableSQL = `SELECT jsonb_build_object(
 'rooms', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', r.id, 'name', r.name, 'capacity', r.capacity, 'active', r.active) ORDER BY r.name, r.id)
    FROM (SELECT * FROM cb_rooms ORDER BY name, id LIMIT 100) r), '[]'::jsonb),
 'rules', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', r.id, 'class_id', r.class_id, 'class_name', r.class_name, 'instructor_id', r.instructor_id,
      'instructor_name', r.instructor_name, 'room_id', r.room_id, 'weekday', r.weekday, 'start_local', r.start_local,
      'duration_minutes', r.duration_minutes, 'capacity', r.capacity, 'kind', r.kind, 'title', r.title, 'cancel_hours', r.cancel_hours, 'valid_from', r.valid_from::text, 'valid_until', r.valid_until::text,
      'class_missing', r.class_missing, 'instructor_missing', r.instructor_missing) ORDER BY r.weekday, r.start_local, r.id)
    FROM (SELECT * FROM cb_rules WHERE active ORDER BY weekday, start_local, id LIMIT 500) r), '[]'::jsonb),
 'sessions', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', s.id, 'rule_id', s.rule_id, 'kind', s.kind, 'class_id', s.class_id, 'class_name', s.class_name,
      'instructor_id', s.instructor_id, 'instructor_name', s.instructor_name, 'room_id', s.room_id, 'starts_at', s.starts_at, 'ends_at', s.ends_at,
      'capacity', s.capacity, 'status', s.status, 'detached', s.detached, 'rule_changed', s.rule_changed,
      'class_missing', s.class_missing, 'instructor_missing', s.instructor_missing, 'booked', s.booked) ORDER BY s.starts_at, s.id)
    FROM (SELECT s.*, ` + takenExpr + ` AS booked
          FROM cb_sessions s WHERE s.starts_at >= $1::timestamptz AND s.starts_at < $2::timestamptz ORDER BY s.starts_at, s.id LIMIT 500) s), '[]'::jsonb),
 'attention', jsonb_build_object(
   'rules', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', r.id, 'class_name', r.class_name, 'class_missing', r.class_missing, 'instructor_missing', r.instructor_missing) ORDER BY r.id)
      FROM (SELECT * FROM cb_rules WHERE active AND (class_missing OR instructor_missing) ORDER BY id LIMIT 100) r), '[]'::jsonb),
   'sessions', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', s.id, 'class_name', s.class_name, 'starts_at', s.starts_at, 'rule_changed', s.rule_changed,
        'class_missing', s.class_missing, 'instructor_missing', s.instructor_missing) ORDER BY s.starts_at, s.id)
      FROM (SELECT * FROM cb_sessions WHERE status = 'scheduled' AND starts_at > now() AND (rule_changed OR class_missing OR instructor_missing)
            ORDER BY starts_at, id LIMIT 100) s), '[]'::jsonb)))`

// timetableSession is a session with its local day and times.
type timetableSession struct {
	ID                int64     `json:"id"`
	RuleID            *int64    `json:"rule_id"`
	Kind              string    `json:"kind"`
	ClassID           string    `json:"class_id"`
	ClassName         string    `json:"class_name"`
	InstructorID      *string   `json:"instructor_id"`
	InstructorName    string    `json:"instructor_name"`
	RoomID            int64     `json:"room_id"`
	StartsAt          time.Time `json:"starts_at"`
	EndsAt            time.Time `json:"ends_at"`
	Capacity          int       `json:"capacity"`
	Status            string    `json:"status"`
	Detached          bool      `json:"detached"`
	RuleChanged       bool      `json:"rule_changed"`
	ClassMissing      bool      `json:"class_missing"`
	InstructorMissing bool      `json:"instructor_missing"`
	Booked            int       `json:"booked"`
	Date              string    `json:"date"`  // local day
	Start             string    `json:"start"` // local HH:MM
	End               string    `json:"end"`
}

// weekStart is the Monday on or before d.
func weekStart(d time.Time) time.Time {
	return d.AddDate(0, 0, -(isoWeekday(d.Weekday()) - 1))
}

// serveTimetable is GET /admin/timetable?week=YYYY-MM-DD: the week's sessions
// with local times, the rooms, the rules, what needs attention and the class
// and instructor pickers. A picker that cannot be read comes back empty with
// pickers_unavailable; the rest still answers.
func serveTimetable(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logStep("timetable settings", err)
	}
	today := now().In(s.Loc)
	first := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if q := r.Query["week"]; len(q) > 0 && q[0] != "" {
		d, ok := validDay(q[0])
		if !ok {
			return failReply(http.StatusBadRequest, "week is YYYY-MM-DD")
		}
		first = d
	}
	first = weekStart(first)
	from := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, s.Loc)
	to := time.Date(first.Year(), first.Month(), first.Day()+7, 0, 0, 0, 0, s.Loc)

	var doc map[string]json.RawMessage
	if err := dbJSON(timetableSQL, &doc, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339)); err != nil {
		logStep("timetable", err)
		return unavailable()
	}
	sessions := []timetableSession{}
	if raw := doc["sessions"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &sessions); err != nil {
			logStep("timetable sessions", err)
			return unavailable()
		}
	}
	for i := range sessions {
		l, e := sessions[i].StartsAt.In(s.Loc), sessions[i].EndsAt.In(s.Loc)
		sessions[i].Date, sessions[i].Start, sessions[i].End = l.Format(dayLayout), l.Format("15:04"), e.Format("15:04")
	}
	reply := map[string]any{
		"ok": true, "week": first.Format(dayLayout), "timezone": s.Loc.String(), "tz_is_default": s.tzIsDefault(),
		"sessions": sessions,
	}
	var att map[string]json.RawMessage
	if json.Unmarshal(doc["attention"], &att) == nil && len(att["sessions"]) > 0 {
		att["sessions"] = withLocalTimes(att["sessions"], s.Loc)
		if b, err := json.Marshal(att); err == nil {
			doc["attention"] = b
		}
	}
	for _, k := range []string{"rooms", "rules", "attention"} {
		if len(doc[k]) == 0 {
			reply[k] = json.RawMessage("[]")
		} else {
			reply[k] = doc[k]
		}
	}
	classes, err1 := listEntries(classSchema)
	instructors, err2 := listEntries(instructorSchema)
	if err1 != nil || err2 != nil {
		classes, instructors = []entry{}, []entry{}
		reply["pickers_unavailable"] = true
		if err := firstErr(err1, err2); err != nil {
			logStep("timetable pickers", err)
		}
	}
	reply["classes"], reply["instructors"] = classes, instructors
	return jsonReply(http.StatusOK, reply)
}

// withLocalTimes adds date (the local day) and start (local HH:MM) to every
// object of a JSON list that has a starts_at instant, so the page never reads
// a UTC or database-zone timestamp as a local one. A list it cannot read comes
// back as it was.
func withLocalTimes(raw json.RawMessage, loc *time.Location) json.RawMessage {
	var items []map[string]any
	if json.Unmarshal(raw, &items) != nil {
		return raw
	}
	for _, it := range items {
		at, ok := it["starts_at"].(string)
		t, err := time.Parse(time.RFC3339, at)
		if !ok || err != nil {
			continue
		}
		l := t.In(loc)
		it["date"], it["start"] = l.Format(dayLayout), l.Format("15:04")
	}
	out, err := json.Marshal(items)
	if err != nil {
		return raw
	}
	return out
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
