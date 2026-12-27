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

// accountArrival is the arrival card of /account: one entry per room with an
// upcoming or running desk day of the customer and some text to show.
func accountArrival(customer int64, s settings) ([]map[string]any, error) {
	var rooms []struct {
		Room string `json:"room"`
		Text string `json:"text"`
	}
	if err := dbJSON(arrivalForCustomerSQL, &rooms, customer); err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, r := range rooms {
		if lines := arrivalLines(arrivalText(r.Text, s)); len(lines) > 0 {
			out = append(out, map[string]any{"room": r.Room, "lines": lines})
		}
	}
	return out, nil
}
