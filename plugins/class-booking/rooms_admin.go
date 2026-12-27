package main

import (
	"net/http"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/rooms", serveRoomsGet)
	adminRoute("POST /admin/rooms", serveRoomSave)
	adminRoute("POST /admin/rooms/{id}/delete", serveRoomDelete)
}

// roomsSQL lists the rooms with their hourly rules (the defaults of a room
// that has none) so the Rooms tab reads both in one call. Prices are read by
// staff of both roles; only the owner may write them.
const roomsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', r.id, 'name', r.name, 'capacity', r.capacity, 'active', r.active, 'arrival_text', r.arrival_text,
  'hours', jsonb_build_object('enabled', COALESCE(h.enabled, false), 'open_hours', COALESCE(h.open_hours, '[]'::jsonb), 'step_minutes', h.step_minutes,
    'min_minutes', COALESCE(h.min_minutes, 30), 'max_minutes', COALESCE(h.max_minutes, 480), 'buffer_minutes', COALESCE(h.buffer_minutes, 0),
    'lead_minutes', COALESCE(h.lead_minutes, 60), 'horizon_days', COALESCE(h.horizon_days, 60), 'hour_price', COALESCE(h.hour_price, 0),
    'half_day_price', h.half_day_price, 'day_price', h.day_price, 'cancel_window_hours', h.cancel_window_hours, 'entry_id', h.entry_id)
  ) ORDER BY r.name, r.id), '[]'::jsonb)
FROM (SELECT * FROM cb_rooms ORDER BY name, id LIMIT 100) r LEFT JOIN cb_room_hours h ON h.room_id = r.id`

// serveRoomsGet is GET /admin/rooms.
func serveRoomsGet(sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logStep("rooms settings", err)
		return unavailable()
	}
	var rooms []map[string]any
	if err := dbJSON(roomsSQL, &rooms); err != nil {
		logStep("rooms", err)
		return unavailable()
	}
	if rooms == nil {
		rooms = []map[string]any{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "rooms": rooms, "currency": s.Currency, "step_default": s.RoomStepMinutesDefault})
}

type roomRow struct {
	ID       int64  `json:"id"` // 0 = new
	Name     string `json:"name"`
	Capacity int    `json:"capacity"`
	Active   *bool  `json:"active"` // absent = true
	// ArrivalText is what a desk-day buyer is told on arrival; nil keeps the
	// stored text, "" clears it. It is written apart from the room (see
	// roomArrivalSQL) and only ever shown to the buyer.
	ArrivalText *string `json:"arrival_text"`
}

// maxArrivalRunes is the longest arrival text.
const maxArrivalRunes = 1000

// roomArrivalSQL sets the arrival text of a room. It never touches the
// sessions, so a text edit moves no claim_seq.
const roomArrivalSQL = `UPDATE cb_rooms SET arrival_text = NULLIF($2::text, ''), updated_at = now() WHERE id = $1::bigint`

// validText reports a trimmed-length-1..max string with no control characters.
func validText(s string, max int) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// roomUpdateSQL saves a room and passes its capacity on to the future classes
// that took the room's capacity when they were generated: not moved by hand,
// not cancelled, and of a rule without a capacity of its own. A class with
// more places given away than the new capacity keeps its old one, and so does
// one that was booked since the statement read it (claim_seq, see bookSQL).
const roomUpdateSQL = `WITH r AS (UPDATE cb_rooms SET name = $2, capacity = $3, active = $4, updated_at = now() WHERE id = $1 RETURNING id),
 s AS (UPDATE cb_sessions s SET capacity = $3, claim_seq = s.claim_seq + 1, updated_at = now() FROM cb_rules ru
   WHERE ru.id = s.rule_id AND ru.room_id = s.room_id AND ru.capacity IS NULL AND s.room_id IN (SELECT id FROM r)
     AND s.starts_at > now() AND s.status = 'scheduled' AND NOT s.detached AND s.capacity <> $3
     AND ` + takenExpr + ` <= $3 AND s.claim_seq = (SELECT x.claim_seq FROM cb_sessions x WHERE x.id = s.id) RETURNING 1)
SELECT jsonb_build_object('id', (SELECT id FROM r))`

// serveRoomSave is POST /admin/rooms: a plain row, id 0 inserts.
func serveRoomSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in roomRow
	if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
		return badRequest()
	}
	if !validText(in.Name, 80) {
		return failReply(http.StatusBadRequest, "the room name is 1 to 80 characters")
	}
	if in.Capacity < 1 || in.Capacity > 500 {
		return failReply(http.StatusBadRequest, "capacity is 1 to 500")
	}
	active := in.Active == nil || *in.Active
	arrival := ""
	if in.ArrivalText != nil {
		if !utf8.ValidString(*in.ArrivalText) {
			return badRequest()
		}
		arrival = plainText(*in.ArrivalText, true)
		if utf8.RuneCountInString(arrival) > maxArrivalRunes {
			return failReply(http.StatusBadRequest, "the arrival info is up to 1000 characters")
		}
	}
	var out struct {
		ID *int64 `json:"id"`
	}
	var err error
	if in.ID > 0 {
		err = dbJSON(roomUpdateSQL, &out, in.ID, in.Name, in.Capacity, active)
	} else {
		err = dbJSON(`WITH r AS (INSERT INTO cb_rooms (name, capacity, active) VALUES ($1, $2, $3) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM r))`, &out, in.Name, in.Capacity, active)
	}
	if err != nil {
		return writeError(err)
	}
	if out.ID == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	if in.ArrivalText != nil {
		if err := dbExec(roomArrivalSQL, *out.ID, arrival); err != nil {
			return writeError(err)
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}

// roomDeleteSQL deletes a room nothing refers to. The answer tells a refused
// delete (the room exists) from an unknown id.
const roomDeleteSQL = `WITH d AS (DELETE FROM cb_rooms WHERE id = $1
   AND NOT EXISTS (SELECT 1 FROM cb_rules WHERE room_id = $1)
   AND NOT EXISTS (SELECT 1 FROM cb_sessions WHERE room_id = $1)
   AND NOT EXISTS (SELECT 1 FROM cb_bookings WHERE room_id = $1) RETURNING 1)
SELECT jsonb_build_object('deleted', EXISTS (SELECT 1 FROM d), 'exists', EXISTS (SELECT 1 FROM cb_rooms WHERE id = $1))`

// serveRoomDelete is POST /admin/rooms/{id}/delete: 409 while a rule or a
// session uses the room (deactivate it instead).
func serveRoomDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	var out struct {
		Deleted bool `json:"deleted"`
		Exists  bool `json:"exists"`
	}
	if err := dbJSON(roomDeleteSQL, &out, id); err != nil {
		return writeError(err)
	}
	switch {
	case out.Deleted:
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	case out.Exists:
		return failReply(http.StatusConflict, "it is in use: deactivate it instead")
	}
	return failReply(http.StatusNotFound, "not found")
}
