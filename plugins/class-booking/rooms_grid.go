package main

import (
	"net/http"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/rooms/grid", serveRoomsGrid)
	adminRoute("POST /admin/rooms/{id}/blocks", serveRoomBlockAdd)
	adminRoute("POST /admin/room-blocks/{id}/delete", serveRoomBlockDelete)
}

// roomsGridSQL answers every active room that has hourly rules (enabled or
// not) with its live bookings and its owner blocks that touch [$1, $2). A held
// booking counts until its hold lapses. "paid_with" says how the booking is
// paid: plan hours (credit or membership), card, or at the desk. Only the
// customer's name leaves the database, never the address.
const roomsGridSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', r.id, 'name', r.name, 'enabled', h.enabled,
  'bookings', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', b.id, 'customer_id', b.customer_id, 'customer_name', c.name,
      'source', b.source, 'status', b.status, 'starts_at', b.starts_at, 'ends_at', b.ends_at, 'price_cents', b.price_cents,
      'paid_with', CASE WHEN b.source IN ('credit', 'membership') THEN 'plan hours' WHEN b.source = 'card' THEN 'card' ELSE 'at the desk' END,
      'purchase_status', p.status, 'purchase_method', p.method, 'paid', b.purchase_id IS NOT NULL) ORDER BY b.starts_at, b.id)
    FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id LEFT JOIN cb_purchases p ON p.id = b.purchase_id
    WHERE b.room_id = r.id AND (b.status IN ('booked', 'attended', 'no_show') OR (b.status = 'held' AND b.hold_expires_at > now()))
      AND b.starts_at < $2::timestamptz AND b.ends_at > $1::timestamptz), '[]'::jsonb),
  'blocks', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', k.id, 'starts_at', k.starts_at, 'ends_at', k.ends_at, 'note', k.note) ORDER BY k.starts_at, k.id)
    FROM cb_room_blocks k WHERE k.room_id = r.id AND k.starts_at < $2::timestamptz AND k.ends_at > $1::timestamptz), '[]'::jsonb)
  ) ORDER BY r.name, r.id), '[]'::jsonb)
FROM cb_rooms r JOIN cb_room_hours h ON h.room_id = r.id WHERE r.active`

// serveRoomsGrid is GET /admin/rooms/grid?day=YYYY-MM-DD: the Rooms today grid
// of one local day (today by default).
func serveRoomsGrid(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logStep("rooms grid settings", err)
		return unavailable()
	}
	n := now().In(s.Loc)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	day := today
	if q := r.Query["day"]; len(q) > 0 && q[0] != "" {
		d, ok := validDay(q[0])
		if !ok {
			return failReply(http.StatusBadRequest, "day is YYYY-MM-DD")
		}
		day = d
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, s.Loc)
	to := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, s.Loc)
	var rooms []map[string]any
	if err := dbJSON(roomsGridSQL, &rooms, instant(from), instant(to)); err != nil {
		logStep("rooms grid", err)
		return unavailable()
	}
	if rooms == nil {
		rooms = []map[string]any{}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "day": day.Format(dayLayout), "prev": day.AddDate(0, 0, -1).Format(dayLayout),
		"next": day.AddDate(0, 0, 1).Format(dayLayout), "today": today.Format(dayLayout), "timezone": s.Loc.String(),
		"from": s.RoomsGridFrom, "to": s.RoomsGridTo, "rooms": rooms,
	})
}

// roomBlockSQL adds one owner block in ONE statement. $1 room, $2 and $3 the
// span, $4 the note. A live booking in the span makes it "taken". The
// hold_seq bump is guarded by the value this statement read: a hold that
// committed meanwhile changed the row, nothing is written and the answer is
// "retry". A room without rules has no guard and nobody can hold it.
const roomBlockSQL = `WITH rm AS (SELECT id FROM cb_rooms WHERE id = $1::bigint),
 hs AS (SELECT hold_seq FROM cb_room_hours WHERE room_id = $1::bigint),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM rm) THEN 'closed'
    WHEN EXISTS (SELECT 1 FROM cb_bookings b WHERE b.room_id = $1::bigint
          AND (b.status IN ('booked', 'attended', 'no_show') OR (b.status = 'held' AND b.hold_expires_at > now()))
          AND $2::timestamptz < b.ends_at AND $3::timestamptz > b.starts_at) THEN 'taken'
    ELSE 'ok' END AS reason),
 lk AS (UPDATE cb_room_hours SET hold_seq = hold_seq + 1 WHERE room_id = $1::bigint AND hold_seq = (SELECT hold_seq FROM hs)
         AND (SELECT reason FROM why) = 'ok' RETURNING room_id),
 b AS (INSERT INTO cb_room_blocks (room_id, starts_at, ends_at, note)
        SELECT $1::bigint, $2::timestamptz, $3::timestamptz, $4::text
         WHERE (SELECT reason FROM why) = 'ok' AND (EXISTS (SELECT 1 FROM lk) OR NOT EXISTS (SELECT 1 FROM hs)) RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM b) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END,
  'id', (SELECT id FROM b))`

// maxBlockSpan is the longest block.
const maxBlockSpan = 366 * 24 * time.Hour

// serveRoomBlockAdd is POST /admin/rooms/{id}/blocks {starts_at, ends_at,
// note}: the room is closed for the span. Blocks may overlap blocks; a booking
// in the span is 409.
func serveRoomBlockAdd(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in struct {
		StartsAt time.Time `json:"starts_at"`
		EndsAt   time.Time `json:"ends_at"`
		Note     string    `json:"note"`
	}
	if !ok || !decodeBody(r, &in) || in.StartsAt.IsZero() || !in.EndsAt.After(in.StartsAt) || in.EndsAt.Sub(in.StartsAt) > maxBlockSpan {
		return badRequest()
	}
	if !utf8.ValidString(in.Note) {
		return badRequest()
	}
	note := plainText(in.Note, false)
	if utf8.RuneCountInString(note) > 200 {
		return failReply(http.StatusBadRequest, "The note is up to 200 characters.")
	}
	for range bookTries {
		var res struct {
			Reason string `json:"reason"`
			ID     *int64 `json:"id"`
		}
		if err := dbJSON(roomBlockSQL, &res, id, instant(in.StartsAt), instant(in.EndsAt), note); err != nil {
			return writeError(err)
		}
		switch res.Reason {
		case "ok":
			return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": res.ID})
		case "taken":
			return failReply(http.StatusConflict, "A booking is in that time.")
		case "closed":
			return failReply(http.StatusNotFound, "not found")
		}
	}
	return unavailable()
}

// serveRoomBlockDelete is POST /admin/room-blocks/{id}/delete.
func serveRoomBlockDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	var got *int64
	if err := dbJSON(`WITH d AS (DELETE FROM cb_room_blocks WHERE id = $1::bigint RETURNING id) SELECT (SELECT id FROM d)`, &got, id); err != nil {
		return writeError(err)
	}
	if got == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
