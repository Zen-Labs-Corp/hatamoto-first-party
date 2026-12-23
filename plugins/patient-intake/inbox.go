package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// $1 from, $2 to (RFC3339, UTC). One jsonb array, oldest first, at most 500.
// A response is keyed by its appointment, else by the day it was submitted;
// a draft without an appointment has no key and is not listed. Nothing here
// opens an answer.
const sqlInbox = `SELECT coalesce(jsonb_agg(x ORDER BY x.at, x.id), '[]'::jsonb) FROM (
 SELECT r.id, r.person, p.name, f.title AS form, r.status, r.kind, r.source, r.flags, r.booking_ref,
   r.appointment_at, r.submitted_at, coalesce(r.appointment_at, r.submitted_at) AS at,
   r.appointment_at IS NULL AS no_appointment,
   EXISTS (SELECT 1 FROM pti_consents c WHERE c.response = r.id AND c.signer = 'guardian') AS guardian
 FROM pti_responses r JOIN pti_people p ON p.id = r.person JOIN pti_forms f ON f.id = r.form
 WHERE coalesce(r.appointment_at, r.submitted_at) >= $1::timestamptz
   AND coalesce(r.appointment_at, r.submitted_at) < $2::timestamptz
 ORDER BY at, r.id LIMIT 500) x`

// inboxRow is one line of the day list. Flags stays nil (key absent) for a
// user who is not a reader.
type inboxRow struct {
	ID            int64      `json:"id"`
	Person        int64      `json:"person"`
	Name          string     `json:"name"`
	Form          string     `json:"form"`
	Status        string     `json:"status"`
	Kind          string     `json:"kind"`
	Source        string     `json:"source"`
	BookingRef    string     `json:"booking_ref"`
	Flags         *int       `json:"flags,omitempty"`
	AppointmentAt *time.Time `json:"appointment_at"`
	SubmittedAt   *time.Time `json:"submitted_at"`
	At            time.Time  `json:"at"`
	NoAppointment bool       `json:"no_appointment"`
	Guardian      bool       `json:"guardian"`
	// Time is At as HH:MM in the site zone, set here: the page does not know
	// the zone.
	Time string `json:"time"`
}

// dayBounds parses a YYYY-MM-DD day in loc ("" is today from now()) and
// returns its midnight and the next midnight. AddDate keeps a day with a
// clock change whole. ok is false for a bad day.
func dayBounds(day string, loc *time.Location) (from, to time.Time, ok bool) {
	if day == "" {
		day = now().In(loc).Format("2006-01-02")
	}
	from, err := time.ParseInLocation("2006-01-02", day, loc)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	return from, from.AddDate(0, 0, 1), true
}

// serveInbox lists the forms of one day for the owner and editors. Everyone
// sees name, form and status; only a reader sees the flag count.
func serveInbox(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := r.User
	if !staffUser(u) {
		return forbidden()
	}
	loc := siteLocation()
	from, to, ok := dayBounds(queryValue(r, "day"), loc)
	if !ok {
		return failReply(http.StatusBadRequest, "bad day")
	}
	reader, err := isReader(u)
	if err != nil {
		logLine("reader check failed code=" + hostCode(err))
		return unavailable()
	}
	rows := []inboxRow{}
	if err := dbJSON(sqlInbox, &rows, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339)); err != nil {
		logLine("inbox failed code=" + hostCode(err))
		return unavailable()
	}
	for i := range rows {
		rows[i].Time = rows[i].At.In(loc).Format("15:04")
		if !reader {
			rows[i].Flags = nil
		}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "day": from.Format("2006-01-02"), "reader": reader, "user_id": u.ID, "role": u.Role,
		"guardian_age": loadSettings().GuardianAge, "responses": rows,
	})
}
