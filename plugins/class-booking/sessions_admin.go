package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/sessions", serveOneOff)
	adminRoute("GET /admin/sessions/{id}", serveSessionGet)
	adminRoute("POST /admin/sessions/{id}", serveSessionChange)
	adminRoute("POST /admin/sessions/{id}/cover", serveSessionCover)
}

// localTime is the instant of a local day and HH:MM in loc.
func localTime(day, hhmm string, loc *time.Location) (time.Time, bool) {
	d, ok := validDay(day)
	t, err := time.Parse("15:04", hhmm)
	if !ok || err != nil || !startRe.MatchString(hhmm) {
		return time.Time{}, false
	}
	return time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), 0, 0, loc), true
}

func instant(t time.Time) string { return t.UTC().Format(time.RFC3339) }

type oneOffRow struct {
	ClassID      string `json:"class_id"`
	InstructorID string `json:"instructor_id"`
	RoomID       int64  `json:"room_id"`
	Date         string `json:"date"`
	Start        string `json:"start"`
	Minutes      int    `json:"minutes"`
	Capacity     *int   `json:"capacity"` // nil = the room's
}

// oneOffSQL adds a session that belongs to no rule. It is detached from the
// start, so no rule edit can replace it. $5 must be a room, else nothing is
// inserted and the id comes back null.
const oneOffSQL = `WITH s AS (INSERT INTO cb_sessions (class_id, class_name, instructor_id, instructor_name, room_id, starts_at, ends_at, capacity, detached)
   SELECT $1, $2, NULLIF($3, ''), $4, rm.id, $6::timestamptz, $7::timestamptz, COALESCE($8::integer, rm.capacity), true FROM cb_rooms rm WHERE rm.id = $5 RETURNING id),
 a AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT $9, $10, 'session_added', 'session', id FROM s)
SELECT jsonb_build_object('id', (SELECT id FROM s))`

// serveOneOff is POST /admin/sessions: one class on one day, in the plugin's
// time zone.
func serveOneOff(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in oneOffRow
	if !decodeBody(r, &in) {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("session settings", err)
		return unavailable() // a write must not guess the time zone
	}
	start, okTime := localTime(in.Date, in.Start, s.Loc)
	switch {
	case !validText(in.ClassID, 64) || (in.InstructorID != "" && !validText(in.InstructorID, 64)):
		return failReply(http.StatusBadRequest, "pick a class")
	case in.RoomID < 1 || in.RoomID > maxID:
		return failReply(http.StatusBadRequest, "pick a room")
	case !okTime:
		return failReply(http.StatusBadRequest, "check the date and the start time")
	case in.Minutes < 5 || in.Minutes > 480:
		return failReply(http.StatusBadRequest, "the length is 5 to 480 minutes")
	case in.Capacity != nil && (*in.Capacity < 1 || *in.Capacity > 500):
		return failReply(http.StatusBadRequest, "capacity is 1 to 500")
	}
	class, instructor, res := resolveClassAndInstructor(in.ClassID, in.InstructorID)
	if res != nil {
		return *res
	}
	var capacity any
	if in.Capacity != nil {
		capacity = *in.Capacity
	}
	var out struct {
		ID *int64 `json:"id"`
	}
	end := start.Add(time.Duration(in.Minutes) * time.Minute)
	if err := dbJSON(oneOffSQL, &out, in.ClassID, capText(class.Name, 200), in.InstructorID, capText(instructor.Name, 200),
		in.RoomID, instant(start), instant(end), capacity, r.User.Role, r.User.ID); err != nil {
		return writeError(err)
	}
	if out.ID == nil {
		return failReply(http.StatusBadRequest, "unknown room")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}

// resolveClassAndInstructor checks the entries a class refers to. The
// instructor is optional. A non-nil answer is the reply to send.
func resolveClassAndInstructor(classID, instructorID string) (class, instructor entry, reply *sdk.HTTPResponse) {
	fail := func(res sdk.HTTPResponse) (entry, entry, *sdk.HTTPResponse) { return entry{}, entry{}, &res }
	class, found, err := resolveEntry(classSchema, classID)
	if err != nil {
		logStep("class lookup", err)
		return fail(unavailable())
	}
	if !found {
		return fail(failReply(http.StatusBadRequest, "unknown class"))
	}
	if instructorID != "" {
		instructor, found, err = resolveEntry(instructorSchema, instructorID)
		if err != nil {
			logStep("instructor lookup", err)
			return fail(unavailable())
		}
		if !found {
			return fail(failReply(http.StatusBadRequest, "unknown instructor"))
		}
	}
	return class, instructor, nil
}

// sessionDetail is one session with its room and the counts. It carries no
// customer data: the front desk lane adds the roster.
type sessionDetail struct {
	timetableSession
	RoomName string `json:"room_name"`
	Waitlist int    `json:"waitlist"`
}

const sessionDetailSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', s.id, 'rule_id', s.rule_id, 'class_id', s.class_id, 'class_name', s.class_name,
   'instructor_id', s.instructor_id, 'instructor_name', s.instructor_name, 'room_id', s.room_id, 'room_name', rm.name,
   'starts_at', s.starts_at, 'ends_at', s.ends_at, 'capacity', s.capacity, 'status', s.status, 'detached', s.detached,
   'rule_changed', s.rule_changed, 'class_missing', s.class_missing, 'instructor_missing', s.instructor_missing,
   'booked', ` + takenExpr + `,
   'waitlist', (SELECT count(*) FROM cb_waitlist w WHERE w.session_id = s.id))
  FROM cb_sessions s JOIN cb_rooms rm ON rm.id = s.room_id WHERE s.id = $1), 'null'::jsonb)`

// serveSessionGet is GET /admin/sessions/{id}.
func serveSessionGet(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("session settings", err)
	}
	var d *sessionDetail
	if err := dbJSON(sessionDetailSQL, &d, id); err != nil {
		logStep("session detail", err)
		return unavailable()
	}
	if d == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	l, e := d.StartsAt.In(s.Loc), d.EndsAt.In(s.Loc)
	d.Date, d.Start, d.End = l.Format(dayLayout), l.Format("15:04"), e.Format("15:04")
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "session": d, "timezone": s.Loc.String()})
}

type changeRow struct {
	Date    string `json:"date"`
	Start   string `json:"start"`
	Minutes int    `json:"minutes"`
	RoomID  int64  `json:"room_id"`
}

// changeSQL moves a session and its bookings in one statement, so a booking
// never shows a different time than its class. The session is detached: a
// rule edit leaves it alone, and the owner has dealt with it, so the
// rule_changed mark goes. A room too small for the places given away,
// or a booking that committed since the statement read the session (the row
// version claim_seq, see bookSQL), changes nothing. The extra columns tell the refusals apart.
const changeSQL = `WITH s AS (UPDATE cb_sessions s SET starts_at = $2::timestamptz, ends_at = $3::timestamptz, room_id = $4, detached = true, rule_changed = false, updated_at = now(),
     claim_seq = s.claim_seq + 1,
     capacity = CASE WHEN s.room_id <> $4 THEN (SELECT capacity FROM cb_rooms WHERE id = $4) ELSE s.capacity END
   WHERE s.id = $1 AND s.status = 'scheduled'
     AND (CASE WHEN s.room_id <> $4 THEN (SELECT capacity FROM cb_rooms WHERE id = $4) ELSE s.capacity END) >= ` + takenExpr + `
     AND s.claim_seq = (SELECT x.claim_seq FROM cb_sessions x WHERE x.id = $1)
   RETURNING id),
 b AS (UPDATE cb_bookings SET starts_at = $2::timestamptz, ends_at = $3::timestamptz, updated_at = now() WHERE session_id IN (SELECT id FROM s) RETURNING 1),
 a AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT $5, $6, 'session_changed', 'session', id FROM s)
SELECT jsonb_build_object('changed', EXISTS (SELECT 1 FROM s), 'bookings', (SELECT count(*) FROM b),
  'session_exists', EXISTS (SELECT 1 FROM cb_sessions WHERE id = $1), 'room_exists', EXISTS (SELECT 1 FROM cb_rooms WHERE id = $4))`

// serveSessionChange is POST /admin/sessions/{id}: a new day, start, length
// and room. No mail goes out: the contract has no change mail.
func serveSessionChange(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in changeRow
	if !ok || !decodeBody(r, &in) {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("session settings", err)
		return unavailable() // a write must not guess the time zone
	}
	start, okTime := localTime(in.Date, in.Start, s.Loc)
	switch {
	case !okTime:
		return failReply(http.StatusBadRequest, "check the date and the start time")
	case in.Minutes < 5 || in.Minutes > 480:
		return failReply(http.StatusBadRequest, "the length is 5 to 480 minutes")
	case in.RoomID < 1 || in.RoomID > maxID:
		return failReply(http.StatusBadRequest, "pick a room")
	}
	end := start.Add(time.Duration(in.Minutes) * time.Minute)
	var out struct {
		Changed       bool `json:"changed"`
		Bookings      int  `json:"bookings"`
		SessionExists bool `json:"session_exists"`
		RoomExists    bool `json:"room_exists"`
	}
	if err := dbJSON(changeSQL, &out, id, instant(start), instant(end), in.RoomID, r.User.Role, r.User.ID); err != nil {
		return writeError(err)
	}
	switch {
	case out.Changed:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": id, "bookings": out.Bookings})
	case !out.SessionExists:
		return failReply(http.StatusNotFound, "not found")
	case !out.RoomExists:
		return failReply(http.StatusBadRequest, "unknown room")
	}
	return failReply(http.StatusConflict, "the room is too small for the bookings, or the class just changed: reload and try again")
}

type coverRow struct {
	InstructorID string `json:"instructor_id"` // empty = no instructor
}

// coverSQL changes the instructor of one session. The session is detached, so
// a rule edit does not undo the cover.
const coverSQL = `WITH s AS (UPDATE cb_sessions SET instructor_id = NULLIF($2, ''), instructor_name = $3, instructor_missing = false, detached = true, rule_changed = false, updated_at = now()
   WHERE id = $1 AND status = 'scheduled' RETURNING id),
 a AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT $4, $5, 'session_cover', 'session', id FROM s)
SELECT jsonb_build_object('changed', EXISTS (SELECT 1 FROM s), 'session_exists', EXISTS (SELECT 1 FROM cb_sessions WHERE id = $1))`

// serveSessionCover is POST /admin/sessions/{id}/cover: {instructor_id}, or ""
// for none. No mail goes out.
func serveSessionCover(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in coverRow
	if !ok || !decodeBody(r, &in) || (in.InstructorID != "" && !validText(in.InstructorID, 64)) {
		return badRequest()
	}
	var instructor entry
	if in.InstructorID != "" {
		var found bool
		var err error
		instructor, found, err = resolveEntry(instructorSchema, in.InstructorID)
		if err != nil {
			logStep("cover lookup", err)
			return unavailable()
		}
		if !found {
			return failReply(http.StatusBadRequest, "unknown instructor")
		}
	}
	var out struct {
		Changed       bool `json:"changed"`
		SessionExists bool `json:"session_exists"`
	}
	if err := dbJSON(coverSQL, &out, id, in.InstructorID, capText(instructor.Name, 200), r.User.Role, r.User.ID); err != nil {
		return writeError(err)
	}
	switch {
	case out.Changed:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": id})
	case !out.SessionExists:
		return failReply(http.StatusNotFound, "not found")
	}
	return failReply(http.StatusConflict, "the class is cancelled")
}
