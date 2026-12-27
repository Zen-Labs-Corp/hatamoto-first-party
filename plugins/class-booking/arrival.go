package main

import "strings"

// Arrival info (how to find the desk room, door codes, Wi-Fi) reaches the buyer
// of a desk day and nobody else. It is read per request from a verified
// session, or into the booked mail, and never into a template func, a
// page-cached page, JSON-LD or an .ics file.

// arrivalText is the arrival info of a room: its own text, else the owner's
// default. room is the database value ("" = none).
func arrivalText(room string, s settings) string {
	if t := strings.TrimSpace(room); t != "" {
		return t
	}
	return strings.TrimSpace(s.ArrivalDefault)
}

// arrivalForCustomerSQL is the rooms of the upcoming or running desk days a
// customer has booked ($1), with their arrival text.
const arrivalForCustomerSQL = `SELECT COALESCE(jsonb_agg(DISTINCT jsonb_build_object('room_id', r.id, 'room', r.name, 'text', COALESCE(r.arrival_text, ''))), '[]'::jsonb)
  FROM cb_bookings b JOIN cb_sessions s ON s.id = b.session_id JOIN cb_rooms r ON r.id = s.room_id
 WHERE b.customer_id = $1::bigint AND b.status = 'booked' AND s.kind = 'day' AND s.ends_at > now()`
