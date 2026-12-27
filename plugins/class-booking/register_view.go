package main

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The register page. An instructor opens the emailed link, which lands on the
// site page /register?t=<token>; render.page fills the class_register section
// there (a plugin route's own HTML is sandboxed without forms).
//
// class_register content: screen "invalid" | "register"; register: class,
// when, instructor, booked, rows [{key, label, mark "in"|"late"|"no"|""}],
// walkins_left, action, ft, saved.

const (
	pathRegister = "/register"
	typeRegister = "class_register"

	// maxWalkins is the most walk-ins one session takes from the register.
	maxWalkins = 30

	registerActionBase = "/p/class-booking/register/"
)

// registerSession is the part of a session the register shows.
type registerSession struct {
	ID             int64     `json:"id"`
	InstructorID   string    `json:"instructor_id"`
	InstructorName string    `json:"instructor_name"`
	ClassName      string    `json:"class_name"`
	Room           string    `json:"room"`
	StartsAt       time.Time `json:"starts_at"`
	Status         string    `json:"status"`
}

const registerSessionSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', s.id, 'instructor_id', s.instructor_id,
   'instructor_name', s.instructor_name, 'class_name', s.class_name, 'room', rm.name, 'starts_at', s.starts_at, 'status', s.status)
  FROM cb_sessions s JOIN cb_rooms rm ON rm.id = s.room_id WHERE s.id = $1::bigint), 'null'::jsonb)`

// registerBookingWhere keeps the bookings that count on a register, never an
// anonymised customer.
const registerBookingWhere = `b.session_id = $1::bigint AND b.status IN ('booked', 'attended', 'no_show') AND c.anonymised_at IS NULL`

// registerInitial is " X." for the initial of the last word of the customer's
// name, "" for a one-word name.
const registerInitial = `LATERAL (SELECT CASE WHEN trim(c.name) ~ '\s' THEN ' ' || upper(left(regexp_replace(trim(c.name), '^.*\s', ''), 1)) || '.' ELSE '' END AS i) ini`

const registerMarkExpr = `CASE r.mark WHEN 'present' THEN 'in' WHEN 'late' THEN 'late' WHEN 'absent' THEN 'no' ELSE '' END`

// registerViewSQL: $1 session. One row per attendee, per booking without
// attendee rows and per walk-in, in order of label. The keys are what the
// form posts: a<attendee id>, b<booking id>, w<register id>.
const registerViewSQL = `SELECT jsonb_build_object(
 'booked', COALESCE((SELECT sum(b.attendee_count) FROM cb_bookings b WHERE b.session_id = $1::bigint AND b.status IN ('booked', 'attended', 'no_show')), 0),
 'walkins', (SELECT count(*) FROM cb_register w WHERE w.session_id = $1::bigint AND w.walkin_name IS NOT NULL),
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('key', x.key, 'label', x.label, 'mark', x.mark) ORDER BY lower(x.label), x.key) FROM (
   SELECT 'a' || a.id AS key, a.first_name || ini.i AS label, ` + registerMarkExpr + ` AS mark
     FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id JOIN cb_attendees a ON a.booking_id = b.id
     LEFT JOIN cb_register r ON r.attendee_id = a.id, ` + registerInitial + `
     WHERE ` + registerBookingWhere + `
   UNION ALL
   SELECT 'b' || b.id, COALESCE(NULLIF(split_part(trim(c.name), ' ', 1), ''), 'Guest') || ini.i, ` + registerMarkExpr + `
     FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id
     LEFT JOIN cb_register r ON r.booking_id = b.id AND r.attendee_id IS NULL, ` + registerInitial + `
     WHERE ` + registerBookingWhere + ` AND NOT EXISTS (SELECT 1 FROM cb_attendees a WHERE a.booking_id = b.id)
   UNION ALL
   SELECT 'w' || r.id, r.walkin_name, ` + registerMarkExpr + `
     FROM cb_register r WHERE r.session_id = $1::bigint AND r.walkin_name IS NOT NULL
 ) x), '[]'::jsonb))`

type registerRow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Mark  string `json:"mark"`
}

type registerView struct {
	Booked  int           `json:"booked"`
	Walkins int           `json:"walkins"`
	Rows    []registerRow `json:"rows"`
}

// registerLink is a register link that passed every check.
type registerLink struct {
	Tok     string
	Key     []byte
	Session registerSession
}

// verifyRegisterLink checks a token against the Go clock and the session as it
// is now: scheduled, the instructor the token was made for, the expiry of the
// session's day. It answers 403 for every refusal and 503 for a database error,
// so a caller cannot tell the refusals apart.
func verifyRegisterLink(tok string, s settings, key []byte) (*registerLink, int) {
	c, ok := parseRegister(tok, now())
	if !ok {
		return nil, http.StatusForbidden
	}
	var sess *registerSession
	if err := dbJSON(registerSessionSQL, &sess, c.SessionID); err != nil {
		logStep("register session", err)
		return nil, http.StatusServiceUnavailable
	}
	if sess == nil || sess.Status != "scheduled" || !registerMACOK(key, c, sess.InstructorID) ||
		c.Exp != registerExpiry(sess.StartsAt, s.Loc).Unix() {
		return nil, http.StatusForbidden
	}
	return &registerLink{Tok: tok, Key: key, Session: *sess}, 0
}

// loadRegisterView reads the rows of a session's register.
func loadRegisterView(sessionID int64) (registerView, error) {
	var v registerView
	err := dbJSON(registerViewSQL, &v, sessionID)
	return v, err
}

// registerContent is the content of the class_register section. A refused link
// shows the "invalid" screen and no names; a database error is returned.
func registerContent(q map[string]string, s settings, key []byte) (map[string]any, error) {
	link, status := verifyRegisterLink(q["t"], s, key)
	if status == http.StatusServiceUnavailable {
		return nil, errors.New("register unavailable")
	}
	if link == nil {
		return map[string]any{"screen": "invalid"}, nil
	}
	v, err := loadRegisterView(link.Session.ID)
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(v.Rows))
	for _, r := range v.Rows {
		rows = append(rows, map[string]any{"key": r.Key, "label": r.Label, "mark": r.Mark})
	}
	left := maxWalkins - v.Walkins
	if left < 0 {
		left = 0
	}
	return map[string]any{
		"screen": "register", "class": link.Session.ClassName, "when": whenText(link.Session.StartsAt, s.Loc),
		"instructor": link.Session.InstructorName, "booked": strconv.Itoa(v.Booked), "rows": rows, "walkins_left": left,
		"action": registerActionBase + link.Tok, "ft": registerFormToken(key, link.Tok), "saved": q["step"] == "saved",
	}, nil
}

// registerPageFilter fills the class_register section of /register. It fails
// open: a settings, key or database error leaves the page as it was. The token
// is never logged.
func registerPageFilter(p sdk.PageContext) sdk.PageContext {
	s, err := loadSettings()
	if err != nil {
		logStep("page settings", err)
		return p
	}
	key, err := signingKey()
	if err != nil {
		logStep("page key", err)
		return p
	}
	content, err := registerContent(p.Query, s, key)
	if err != nil {
		logStep("page register", err)
		return p
	}
	return placeSection(p, typeRegister, content)
}
