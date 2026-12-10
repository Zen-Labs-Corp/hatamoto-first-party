package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"strings"

	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFunc("next_sessions", nextSessionsFunc)
	guest.OnFunc("teaches", teachesFunc)
}

const (
	nextSessionsLimit = 5
	teachesLimit      = 8
)

// upcomingSQL lists the scheduled sessions of one class or instructor that
// start in the next seven days. col is one of two constants, never input.
func upcomingSQL(col string) string {
	return `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY x.starts_at), '[]'::jsonb) FROM (SELECT s.id, s.class_id, s.class_name, r.name AS room_name, s.starts_at, s.ends_at FROM cb_sessions s JOIN cb_rooms r ON r.id = s.room_id WHERE s.` + col + ` = $1 AND s.status = 'scheduled' AND s.starts_at > now() AND s.starts_at <= now() + interval '7 days' ORDER BY s.starts_at LIMIT $2) x`
}

// loadUpcoming reads at most limit upcoming sessions of a class
// (col "class_id") or an instructor (col "instructor_id") with one query.
func loadUpcoming(col, id string, limit int) ([]sessionRow, error) {
	var rows []sessionRow
	err := dbJSON(upcomingSQL(col), &rows, id, limit)
	return rows, err
}

// upcomingText runs a func: one entry id argument, the sessions as text, ""
// on any problem. A func that fails is paused by the host, so none returns an
// error. line writes one session.
func upcomingText(args []jsontext.Value, col string, limit int, line func(sessionRow, string) string) (out string) {
	defer func() {
		if recover() != nil {
			out = ""
		}
	}()
	if len(args) != 1 {
		return ""
	}
	var id string
	if json.Unmarshal(args[0], &id) != nil || !entryIDRe.MatchString(id) {
		return ""
	}
	s, err := loadSettings()
	if err != nil {
		return ""
	}
	rows, err := loadUpcoming(col, id, limit)
	if err != nil {
		return ""
	}
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		parts = append(parts, line(r, r.StartsAt.In(s.Loc).Format("Mon 15:04")))
	}
	return strings.Join(parts, ", ")
}

// nextSessionsFunc is the template func `plugin_class_booking_next_sessions
// <class entry id>`: "Mon 07:00, Wed 07:00".
func nextSessionsFunc(args []jsontext.Value) (string, error) {
	return upcomingText(args, "class_id", nextSessionsLimit, func(_ sessionRow, when string) string { return when }), nil
}

// teachesFunc is the template func `plugin_class_booking_teaches <instructor
// entry id>`: "Reformer Foundations Mon 07:00, Reformer Strength Mon 18:00".
func teachesFunc(args []jsontext.Value) (string, error) {
	return upcomingText(args, "instructor_id", teachesLimit, func(r sessionRow, when string) string { return r.ClassName + " " + when }), nil
}
