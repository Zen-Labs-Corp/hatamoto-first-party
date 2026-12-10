package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/rules", serveRuleSave)
	adminRoute("POST /admin/rules/{id}/delete", serveRuleDelete)
}

var startRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// generateBudget is how long a rule save may spend generating; the hook limit
// is 10 s and the hourly job tops up the rest.
const generateBudget = 8 * time.Second

type ruleRow struct {
	ID              int64  `json:"id"` // 0 = new
	ClassID         string `json:"class_id"`
	InstructorID    string `json:"instructor_id"` // empty = none yet
	RoomID          int64  `json:"room_id"`
	Weekday         int    `json:"weekday"`
	StartLocal      string `json:"start_local"`
	DurationMinutes int    `json:"duration_minutes"`
	Capacity        *int   `json:"capacity"` // nil = the room's
	ValidFrom       string `json:"valid_from"`
	ValidUntil      string `json:"valid_until"`
	Active          *bool  `json:"active"` // absent = true
}

// A rule save is one statement. It writes the rule, deletes the future
// sessions of the rule that nothing refers to (not moved by hand, no booking
// of any kind) and audits. The future sessions that stay and that the rule
// still drives (booked, not detached, not cancelled) are marked rule_changed
// when differs says the edit would have changed them, and unmarked when it
// would not; the marked ones come back so the page can list them. head is the
// CTE named r that returns the rule id and its new values.
func ruleStatement(head, differs, rolePos, idPos, action string) string {
	return `WITH ` + head + `,
 d AS (DELETE FROM cb_sessions s WHERE s.rule_id IN (SELECT id FROM r) AND s.starts_at > now() AND NOT s.detached AND s.status = 'scheduled'
   AND NOT EXISTS (SELECT 1 FROM cb_bookings b WHERE b.session_id = s.id) RETURNING s.id),
 k AS (UPDATE cb_sessions s SET rule_changed = (` + differs + `), updated_at = now() FROM r WHERE s.rule_id = r.id AND s.starts_at > now()
   AND NOT s.detached AND s.status = 'scheduled' AND s.id NOT IN (SELECT id FROM d) RETURNING s.id, s.starts_at, s.rule_changed),
 a AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT ` + rolePos + `, ` + idPos + `, '` + action + `', 'rule', id FROM r)
SELECT jsonb_build_object('id', (SELECT id FROM r),
  'kept', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', k.id, 'starts_at', k.starts_at) ORDER BY k.starts_at) FROM k WHERE k.rule_changed), '[]'::jsonb))`
}

// ruleDiffers is true for a kept session whose time, length, room, class or
// instructor differs from the rule just saved. $14 is the plugin time zone.
const ruleDiffers = `(s.starts_at AT TIME ZONE $14::text)::time <> r.start_local::time
   OR extract(isodow FROM s.starts_at AT TIME ZONE $14::text)::int <> r.weekday
   OR s.ends_at - s.starts_at <> make_interval(mins => r.duration_minutes)
   OR s.room_id <> r.room_id OR s.class_id <> r.class_id OR s.instructor_id IS DISTINCT FROM r.instructor_id`

var (
	ruleUpdateSQL = ruleStatement(`r AS (UPDATE cb_rules SET class_id = $2, class_name = $3, instructor_id = NULLIF($4, ''), instructor_name = $5, room_id = $6,
   weekday = $7, start_local = $8, duration_minutes = $9, capacity = $10, valid_from = $11::date, valid_until = NULLIF($12, '')::date,
   active = $13, class_missing = false, instructor_missing = false, updated_at = now() WHERE id = $1
   RETURNING id, class_id, instructor_id, room_id, weekday, start_local, duration_minutes)`, ruleDiffers, "$15", "$16", "rule_saved")
	ruleInsertSQL = `WITH r AS (INSERT INTO cb_rules (class_id, class_name, instructor_id, instructor_name, room_id, weekday, start_local, duration_minutes, capacity, valid_from, valid_until, active)
   VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7, $8, $9, $10::date, NULLIF($11, '')::date, $12) RETURNING id),
 a AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT $13, $14, 'rule_saved', 'rule', id FROM r)
SELECT jsonb_build_object('id', (SELECT id FROM r), 'kept', '[]'::jsonb)`
	// A deactivated rule drives nothing: every booked session it leaves is marked.
	ruleDeactivateSQL = ruleStatement(`r AS (UPDATE cb_rules SET active = false, updated_at = now() WHERE id = $1 RETURNING id)`, `true`, "$2", "$3", "rule_deactivated")
)

func capText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// serveRuleSave is POST /admin/rules: a plain row, id 0 inserts. The class
// (and the instructor, when given) must be entries of the right schema.
func serveRuleSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in ruleRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("rule settings", err)
		return unavailable() // a write must not guess the time zone
	}
	if in.ValidFrom == "" {
		in.ValidFrom = now().In(s.Loc).Format(dayLayout)
	}
	from, okFrom := validDay(in.ValidFrom)
	until, okUntil := validDay(in.ValidUntil)
	switch {
	case !validText(in.ClassID, 64) || (in.InstructorID != "" && !validText(in.InstructorID, 64)):
		return failReply(http.StatusBadRequest, "pick a class")
	case in.RoomID < 1 || in.RoomID > maxID:
		return failReply(http.StatusBadRequest, "pick a room")
	case in.Weekday < 1 || in.Weekday > 7:
		return failReply(http.StatusBadRequest, "pick a weekday")
	case !startRe.MatchString(in.StartLocal):
		return failReply(http.StatusBadRequest, "the start time is HH:MM")
	case in.DurationMinutes < 5 || in.DurationMinutes > 480:
		return failReply(http.StatusBadRequest, "the length is 5 to 480 minutes")
	case in.Capacity != nil && (*in.Capacity < 1 || *in.Capacity > 500):
		return failReply(http.StatusBadRequest, "capacity is 1 to 500")
	case !okFrom || (in.ValidUntil != "" && (!okUntil || until.Before(from))):
		return failReply(http.StatusBadRequest, "check the dates")
	}
	class, found, err := resolveEntry(classSchema, in.ClassID)
	if err != nil {
		logStep("rule class", err)
		return unavailable()
	}
	if !found {
		return failReply(http.StatusBadRequest, "unknown class")
	}
	var instructor entry
	if in.InstructorID != "" {
		instructor, found, err = resolveEntry(instructorSchema, in.InstructorID)
		if err != nil {
			logStep("rule instructor", err)
			return unavailable()
		}
		if !found {
			return failReply(http.StatusBadRequest, "unknown instructor")
		}
	}
	active := in.Active == nil || *in.Active
	var capacity any
	if in.Capacity != nil {
		capacity = *in.Capacity
	}
	shared := []any{in.ClassID, capText(class.Name, 200), in.InstructorID, capText(instructor.Name, 200), in.RoomID, in.Weekday,
		in.StartLocal, in.DurationMinutes, capacity, in.ValidFrom, in.ValidUntil, active}
	var sql string
	var args []any
	if in.ID > 0 {
		sql, args = ruleUpdateSQL, append(append([]any{in.ID}, shared...), s.Loc.String(), r.User.Role, r.User.ID)
	} else {
		sql, args = ruleInsertSQL, append(shared, r.User.Role, r.User.ID)
	}
	return runRuleStatement(sql, args, active, s.Loc)
}

// serveRuleDelete is POST /admin/rules/{id}/delete: the rule is deactivated,
// never deleted (sessions refer to it), and its unbooked future sessions go.
func serveRuleDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	s, err := loadSettings() // only to show the kept classes in local time
	if err != nil {
		logStep("rule settings", err)
	}
	return runRuleStatement(ruleDeactivateSQL, []any{id, r.User.Role, r.User.ID}, false, s.Loc)
}

// runRuleStatement runs a rule write and, for an active rule, generates its
// horizon at once. A generator failure is logged; the save still answers.
func runRuleStatement(sql string, args []any, generate bool, loc *time.Location) sdk.HTTPResponse {
	var out struct {
		ID   *int64          `json:"id"`
		Kept json.RawMessage `json:"kept"`
	}
	if err := dbJSON(sql, &out, args...); err != nil {
		return writeError(err)
	}
	if out.ID == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	if len(out.Kept) == 0 {
		out.Kept = json.RawMessage("[]")
	}
	if generate {
		deadline := now().Add(generateBudget)
		if _, err := generateSessions(*out.ID, func() bool { return now().After(deadline) }); err != nil {
			logStep("rule generate", err)
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID, "kept": withLocalTimes(out.Kept, loc)})
}

func validDay(d string) (time.Time, bool) {
	t, err := time.Parse(dayLayout, d)
	return t, err == nil && t.Year() >= 2000 && t.Year() <= 2100
}
