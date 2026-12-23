package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// opBody is the write body of the admin routes (contract section 7): an
// operation and one row.
type opBody[T any] struct {
	Op  string `json:"op"`
	Row T      `json:"row"`
}

// readOp decodes an {op, row} body. It returns a reply when the body is bad or
// the op is neither save nor delete.
func readOp[T any](r sdk.HTTPRequest) (op string, row T, res *sdk.HTTPResponse) {
	var b opBody[T]
	if msg := decodeBody(r, &b); msg != "" {
		out := failReply(http.StatusBadRequest, msg)
		return "", row, &out
	}
	if b.Op != "save" && b.Op != "delete" {
		out := failReply(http.StatusBadRequest, "op is save or delete")
		return "", row, &out
	}
	return b.Op, b.Row, nil
}

// hostMessageHas reports whether err is a host error whose message names s,
// for example a violated constraint.
func hostMessageHas(err error, s string) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && strings.Contains(he.Message, s)
}

// validName checks a display name of 1 to max characters without control characters.
func validName(s string, max int) bool {
	n := utf8.RuneCountInString(s)
	return n >= 1 && n <= max && utf8.ValidString(s) && !hasControl(s)
}

// validEmail accepts an empty address or one plain address.
func validEmail(e string) bool {
	if e == "" {
		return true
	}
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && len(e) <= 254 && !hasControl(e)
}

const staffListSQL = `SELECT jsonb_build_object('staff', COALESCE((SELECT jsonb_agg(jsonb_build_object(
   'id', s.id, 'name', s.name, 'email', s.email, 'linked', s.entry_id IS NOT NULL, 'active', s.active,
   'bookable', s.bookable, 'role', s.role, 'sort', s.sort, 'has_video_link', s.video_link IS NOT NULL,
   'hours', COALESCE((SELECT jsonb_agg(jsonb_build_object('weekday', h.weekday, 'start_minute', h.start_minute,
       'end_minute', h.end_minute) ORDER BY h.weekday, h.start_minute)
     FROM sbk_hours h WHERE h.staff_id = s.id), '[]'::jsonb),
   'services', COALESCE((SELECT jsonb_agg(jsonb_build_object('service_id', ss.service_id, 'name', v.name,
       'duration_minutes', COALESCE(ss.duration_minutes, v.duration_minutes),
       'price_cents', COALESCE(ss.price_cents, v.price_from_cents), 'price_is_own', ss.price_cents IS NOT NULL,
       'buffer_after_minutes', v.buffer_after_minutes) ORDER BY v.sort, v.name, v.service_id)
     FROM sbk_staff_services ss JOIN sbk_services v ON v.service_id = ss.service_id WHERE ss.staff_id = s.id), '[]'::jsonb))
   ORDER BY s.sort, s.name, s.id)
  FROM (SELECT * FROM sbk_staff ORDER BY sort, name, id LIMIT 200) s), '[]'::jsonb))`

type hoursSpan struct {
	Weekday int    `json:"weekday"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

type staffService struct {
	ServiceID string `json:"service_id"`
	Name      string `json:"name"`
	Duration  int    `json:"duration_minutes"`
	Price     *int64 `json:"price_cents"`
	// PriceIsOwn is true when the person's own price replaces the page's "from" price.
	PriceIsOwn bool `json:"price_is_own"`
	Buffer     int  `json:"buffer_after_minutes"`
}

type staffView struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	Sort     int    `json:"sort"`
	Linked   bool   `json:"linked"`
	Active   bool   `json:"active"`
	Bookable bool   `json:"bookable"`
	// HasVideoLink says a link is stored; the link itself is never returned.
	HasVideoLink bool           `json:"has_video_link"`
	Hours        []hoursSpan    `json:"hours"`
	Services     []staffService `json:"services"`
}

// serveStaffList is GET /admin/staff for owner and editor: every person with
// the weekly hours and the services they do (the Team tab).
func serveStaffList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var res struct {
		Staff []struct {
			staffView
			Hours []struct {
				Weekday     int `json:"weekday"`
				StartMinute int `json:"start_minute"`
				EndMinute   int `json:"end_minute"`
			} `json:"hours"`
		} `json:"staff"`
	}
	if err := dbJSON(staffListSQL, &res); err != nil {
		return unavailable()
	}
	out := make([]staffView, 0, len(res.Staff))
	for _, s := range res.Staff {
		v := s.staffView
		v.Hours = make([]hoursSpan, 0, len(s.Hours))
		for _, h := range s.Hours {
			v.Hours = append(v.Hours, hoursSpan{h.Weekday, clockText(h.StartMinute), clockText(h.EndMinute)})
		}
		if v.Services == nil {
			v.Services = []staffService{}
		}
		out = append(out, v)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "timezone": loadSettings().Timezone, "staff": out})
}

type staffRowIn struct {
	ID       int64   `json:"id"`
	Name     *string `json:"name"`
	Email    *string `json:"email"`
	Bookable *bool   `json:"bookable"`
	// VideoLink: absent = unchanged, "" = remove, else an https link.
	VideoLink *string `json:"video_link"`
}

// serveStaffWrite is POST /admin/staff, owner only. Save creates a person
// without a page (id 0) or updates email and bookable, and the name of a
// person without a page; delete retires a person without a page. People with
// a team page are renamed and retired through the page.
func serveStaffWrite(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	op, row, bad := readOp[staffRowIn](r)
	if bad != nil {
		return *bad
	}
	if op == "delete" {
		return retireStaff(row.ID)
	}
	if row.ID < 0 {
		return failReply(http.StatusBadRequest, "pick a person")
	}
	var name, email any
	if row.Name != nil {
		n := strings.TrimSpace(*row.Name)
		if !validName(n, 120) {
			return failReply(http.StatusBadRequest, "the name is 1 to 120 characters")
		}
		name = n
	}
	if row.Email != nil {
		e := strings.TrimSpace(*row.Email)
		if !validEmail(e) {
			return failReply(http.StatusBadRequest, "the email address is not valid")
		}
		email = e
	}
	var video string
	if row.VideoLink != nil {
		video = strings.TrimSpace(*row.VideoLink)
		if video != "" && (!httpsURL(video) || len(video) > sdk.MaxSealPlaintextBytes) {
			return failReply(http.StatusBadRequest, "Enter an https video link (up to 64 KB).")
		}
	}
	var bookable any
	if row.Bookable != nil {
		bookable = *row.Bookable
	}
	var out struct {
		ID *int64 `json:"id"`
	}
	var err error
	if row.ID == 0 {
		if name == nil {
			return failReply(http.StatusBadRequest, "the name is 1 to 120 characters")
		}
		err = dbJSON(`WITH i AS (INSERT INTO sbk_staff (name, email, bookable)
    VALUES ($1::text, COALESCE($2::text, ''), COALESCE($3::boolean, true)) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM i))`, &out, name, email, bookable)
	} else {
		err = dbJSON(`WITH u AS (UPDATE sbk_staff SET
    name = CASE WHEN entry_id IS NULL THEN COALESCE($2::text, name) ELSE name END,
    email = COALESCE($3::text, email), bookable = COALESCE($4::boolean, bookable), updated_at = now()
  WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM u))`, &out, row.ID, name, email, bookable)
	}
	if err != nil {
		return unavailable()
	}
	if out.ID == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	if row.VideoLink != nil {
		if res := storeVideoLink(*out.ID, video); res != nil {
			return *res
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}

// storeVideoLink seals a person's video link and stores it; an empty link
// clears it. It returns a reply only on failure and never stores the plain
// text.
func storeVideoLink(id int64, link string) *sdk.HTTPResponse {
	sealed, err := sealStaff(id, link)
	if err != nil {
		out := failReply(http.StatusServiceUnavailable, "Could not store the video link; try again.")
		return &out
	}
	var arg any
	if sealed != "" {
		arg = sealed
	}
	var res struct {
		ID *int64 `json:"id"`
	}
	if err := dbJSON(`WITH u AS (UPDATE sbk_staff SET video_link = $2::text, updated_at = now() WHERE id = $1::bigint RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM u))`, &res, id, arg); err != nil {
		out := failReply(http.StatusServiceUnavailable, "Could not store the video link; try again.")
		return &out
	}
	return nil
}

// retireStaff deactivates a person without a team page. Bookings point at
// staff rows, so nothing is deleted.
func retireStaff(id int64) sdk.HTTPResponse {
	if id < 1 {
		return failReply(http.StatusNotFound, "not found")
	}
	var out struct {
		Found bool `json:"found"`
		Done  bool `json:"done"`
	}
	if err := dbJSON(`WITH u AS (UPDATE sbk_staff SET active = false, updated_at = now()
  WHERE id = $1 AND entry_id IS NULL RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM sbk_staff WHERE id = $1), 'done', EXISTS (SELECT 1 FROM u))`, &out, id); err != nil {
		return unavailable()
	}
	switch {
	case !out.Found:
		return failReply(http.StatusNotFound, "not found")
	case !out.Done:
		return failReply(http.StatusBadRequest, "remove their team page to retire them")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": id})
}

type hoursRowIn struct {
	StaffID int64       `json:"staff_id"`
	Hours   []hoursSpan `json:"hours"`
}

const maxHoursRows = 28

// validHours turns the spans into rows of minutes and checks them: weekday 1
// to 7, start before end, multiples of 5, no overlap within a weekday.
func validHours(spans []hoursSpan) ([]map[string]int, string) {
	if len(spans) > maxHoursRows {
		return nil, "at most 28 spans a week"
	}
	rows := make([]map[string]int, 0, len(spans))
	type span struct{ start, end int }
	byDay := map[int][]span{}
	for _, s := range spans {
		start, ok1 := parseClock(s.Start)
		end, ok2 := parseClock(s.End)
		switch {
		case s.Weekday < 1 || s.Weekday > 7:
			return nil, "weekday is 1 (Monday) to 7 (Sunday)"
		case !ok1 || !ok2 || start >= 1440:
			return nil, "times are HH:MM in steps of 5 minutes"
		case end <= start:
			return nil, "each span ends after it starts"
		}
		for _, o := range byDay[s.Weekday] {
			if start < o.end && o.start < end {
				return nil, "hours overlap on " + time.Weekday(s.Weekday%7).String()
			}
		}
		byDay[s.Weekday] = append(byDay[s.Weekday], span{start, end})
		rows = append(rows, map[string]int{"weekday": s.Weekday, "start_minute": start, "end_minute": end})
	}
	return rows, ""
}

// serveHoursWrite is POST /admin/hours, owner only: save replaces one
// person's week, delete clears it.
func serveHoursWrite(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	op, row, bad := readOp[hoursRowIn](r)
	if bad != nil {
		return *bad
	}
	if row.StaffID < 1 {
		return failReply(http.StatusBadRequest, "pick a person")
	}
	rows := []map[string]int{}
	if op == "save" {
		var msg string
		if rows, msg = validHours(row.Hours); msg != "" {
			return failReply(http.StatusBadRequest, msg)
		}
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return unavailable()
	}
	var out struct {
		StaffOK bool `json:"staff_ok"`
	}
	// Rows of the week that are not in the new list go; the others are
	// upserted, so no key is deleted and inserted in the same statement.
	if err := dbJSON(`WITH n AS (SELECT * FROM jsonb_to_recordset($2::jsonb) AS x(weekday int, start_minute int, end_minute int)),
 d AS (DELETE FROM sbk_hours h WHERE h.staff_id = $1
    AND NOT EXISTS (SELECT 1 FROM n WHERE n.weekday = h.weekday AND n.start_minute = h.start_minute) RETURNING 1),
 up AS (INSERT INTO sbk_hours (staff_id, weekday, start_minute, end_minute)
    SELECT $1, weekday, start_minute, end_minute FROM n WHERE EXISTS (SELECT 1 FROM sbk_staff WHERE id = $1)
    ON CONFLICT ON CONSTRAINT sbk_hours_key DO UPDATE SET end_minute = EXCLUDED.end_minute RETURNING 1)
SELECT jsonb_build_object('staff_ok', EXISTS (SELECT 1 FROM sbk_staff WHERE id = $1))`, &out, row.StaffID, string(b)); err != nil {
		return unavailable()
	}
	if !out.StaffOK {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "staff_id": row.StaffID})
}
