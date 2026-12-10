package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/bookings/{id}/checkin", serveCheckin)
	adminRoute("POST /admin/bookings/{id}/noshow", serveNoShow)
}

// checkinSQL marks a booking attended: a booked or no-show booking of a class
// that has not been cancelled. The audit row comes from the same statement and
// only when this call changed the booking, so a second click writes nothing.
// $1 booking, $2 actor role, $3 actor id.
const checkinSQL = `WITH u AS (UPDATE cb_bookings x SET status = 'attended', attended_at = now(), updated_at = now()
   FROM cb_sessions s WHERE x.id = $1::bigint AND s.id = x.session_id AND s.status = 'scheduled' AND x.status IN ('booked', 'no_show')
   RETURNING x.id),
 a AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT $2::text, $3::text, 'checkin', 'booking', id FROM u RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u), 'found', EXISTS (SELECT 1 FROM cb_bookings WHERE id = $1::bigint),
  'status', COALESCE((SELECT status FROM cb_bookings WHERE id = $1::bigint), ''))`

// noshowSQL marks a booked place no-show once the class has started. It writes
// no ledger row whatever the late-cancel rule is: a limited membership counts
// the no-show in its allowance, a spent credit stays spent, an unlimited
// membership only records the status. $1 booking, $2 actor role, $3 actor id.
const noshowSQL = `WITH u AS (UPDATE cb_bookings x SET status = 'no_show', updated_at = now()
   WHERE x.id = $1::bigint AND x.status = 'booked' AND x.starts_at <= now() RETURNING x.id),
 a AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT $2::text, $3::text, 'noshow', 'booking', id FROM u RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u), 'found', EXISTS (SELECT 1 FROM cb_bookings WHERE id = $1::bigint),
  'status', COALESCE((SELECT status FROM cb_bookings WHERE id = $1::bigint), ''))`

// emptyBody accepts no body or an empty JSON object, nothing else.
func emptyBody(r sdk.HTTPRequest) bool {
	if strings.TrimSpace(r.Body) == "" && r.BodyB64 == "" {
		return true
	}
	var none struct{}
	return decodeBody(r, &none)
}

// markBooking runs one guarded desk mark for the booking in the path.
func markBooking(r sdk.HTTPRequest, step, sql, target, conflict string) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok || !emptyBody(r) {
		return badRequest()
	}
	role, user := actor(r)
	var res markResult
	if err := dbJSON(sql, &res, id, role, user); err != nil {
		logStep(step, err)
		return unavailable()
	}
	res, err := settleMark(res, id)
	if err != nil {
		logStep(step, err)
		return unavailable()
	}
	return deskMark(res, target, conflict)
}

// serveCheckin is POST /admin/bookings/{id}/checkin.
func serveCheckin(r sdk.HTTPRequest) sdk.HTTPResponse {
	return markBooking(r, "checkin", checkinSQL, "attended", "This booking cannot be checked in.")
}

// serveNoShow is POST /admin/bookings/{id}/noshow.
func serveNoShow(r sdk.HTTPRequest) sdk.HTTPResponse {
	return markBooking(r, "no-show", noshowSQL, "no_show", "Only a booked class that has started can be marked no-show.")
}
