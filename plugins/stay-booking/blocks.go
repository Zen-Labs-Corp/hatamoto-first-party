package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

type blockReq struct {
	Scope      string `json:"scope"` // unit, room_type or hotel
	UnitID     int64  `json:"unit_id"`
	RoomTypeID string `json:"room_type_id"`
	FirstNight string `json:"first_night"`
	LastNight  string `json:"last_night"` // inclusive
	Note       string `json:"note"`
}

// maxBlockNights keeps one block to two years.
const maxBlockNights = 731

// blockSQL ($1 scope, $2 unit id or NULL, $3 room type or NULL, $4 first
// night, $5 last night, $6 note) closes the dates unless a live night of the
// affected units lies in them. Live means a booking or an unexpired hold;
// imported nights are the channel's and do not refuse a block (the clash shows
// on Today). The answer lists what is in the way, per room and guest.
const blockSQL = `WITH hit AS (
  SELECT su.label, COALESCE(b.guest_name, '') AS guest, n.night
  FROM stay_nights n JOIN stay_units su ON su.id = n.unit_id LEFT JOIN stay_bookings b ON b.id = n.booking_id
  WHERE n.ical_event_id IS NULL AND (n.booking_id IS NOT NULL OR n.expires_at > now())
    AND n.night >= $4::date AND n.night <= $5::date
    AND ($1::text = 'hotel' OR ($1::text = 'room_type' AND su.room_type_id = $3::text) OR ($1::text = 'unit' AND su.id = $2::bigint))),
target AS (SELECT CASE $1::text WHEN 'hotel' THEN true
    WHEN 'room_type' THEN EXISTS (SELECT 1 FROM stay_room_types WHERE id = $3::text)
    ELSE EXISTS (SELECT 1 FROM stay_units WHERE id = $2::bigint) END AS ok),
ins AS (INSERT INTO stay_closed_dates (unit_id, room_type_id, first_night, last_night, note)
  SELECT $2::bigint, $3::text, $4::date, $5::date, $6::text
  WHERE NOT EXISTS (SELECT 1 FROM hit) AND (SELECT ok FROM target) RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM ins), 'target_ok', (SELECT ok FROM target),
  'hits', (SELECT COALESCE(jsonb_agg(jsonb_build_object('label', h.label, 'guest', h.guest, 'first', h.first, 'last', h.last)
      ORDER BY h.label, h.first), '[]'::jsonb)
    FROM (SELECT label, guest, min(night) AS first, max(night) AS last FROM hit GROUP BY label, guest
          ORDER BY label, min(night) LIMIT 20) h))`

type blockHit struct {
	Label string `json:"label"`
	Guest string `json:"guest"`
	First string `json:"first"`
	Last  string `json:"last"`
}

// nightSpan formats inclusive nights as "18-19 Mar" or "18 Mar".
func nightSpan(first, last string) string {
	if first == last {
		if d, err := time.Parse(dateLayout, first); err == nil {
			return strconv.Itoa(d.Day()) + " " + d.Format("Jan")
		}
	}
	return dayRange(first, last)
}

// hitText is "Ito, 201: 18-19 Mar" (a hold with no booking reads "held").
func hitText(h blockHit) string {
	who := h.Guest
	if who == "" {
		who = "held"
	}
	return who + ", " + h.Label + ": " + nightSpan(h.First, h.Last)
}

// validBlock checks a block request; msg is empty when it is fine.
func validBlock(in blockReq) string {
	switch in.Scope {
	case "hotel":
		if in.UnitID != 0 || in.RoomTypeID != "" {
			return "the whole hotel takes no room"
		}
	case "room_type":
		if in.UnitID != 0 || !roomTypeIDRe.MatchString(in.RoomTypeID) {
			return "pick a room type"
		}
	case "unit":
		if in.UnitID < 1 || in.RoomTypeID != "" {
			return "pick a room"
		}
	default:
		return "scope is unit, room_type or hotel"
	}
	first, err1 := time.Parse(dateLayout, in.FirstNight)
	last, err2 := time.Parse(dateLayout, in.LastNight)
	switch {
	case err1 != nil || err2 != nil:
		return "dates are YYYY-MM-DD"
	case last.Before(first):
		return "the last night is before the first"
	case first.Year() < 2000 || last.Year() > 2100 || last.Sub(first) > (maxBlockNights-1)*24*time.Hour:
		return "a block is up to two years"
	case utf8.RuneCountInString(in.Note) > 200 || !utf8.ValidString(in.Note) || hasControl(in.Note):
		return "the note is up to 200 characters"
	}
	return ""
}

// serveBlockCreate is POST /admin/blocks for owner and editor.
func serveBlockCreate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var in blockReq
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if msg := validBlock(in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var unit, rt any
	switch in.Scope {
	case "unit":
		unit = in.UnitID
	case "room_type":
		rt = in.RoomTypeID
	}
	var out struct {
		ID       *int64     `json:"id"`
		TargetOK bool       `json:"target_ok"`
		Hits     []blockHit `json:"hits"`
	}
	if err := dbJSON(blockSQL, &out, in.Scope, unit, rt, in.FirstNight, in.LastNight, strings.TrimSpace(in.Note)); err != nil {
		return unavailable()
	}
	switch {
	case !out.TargetOK:
		return failReply(http.StatusNotFound, "room not found")
	case out.ID == nil:
		texts := make([]string, len(out.Hits))
		for i, h := range out.Hits {
			texts[i] = hitText(h)
		}
		return failReply(http.StatusConflict, fmt.Sprintf("bookings are in the way: %s", strings.Join(texts, "; ")))
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}

// serveBlockDelete is POST /admin/blocks/{id}/delete for owner and editor.
func serveBlockDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := bookingID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	n, err := dbExecN(`DELETE FROM stay_closed_dates WHERE id = $1`, id)
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
