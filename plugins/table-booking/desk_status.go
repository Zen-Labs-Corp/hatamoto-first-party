package main

import (
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/bookings/{id}/seated", serveSeated)
	adminRoute("POST /admin/bookings/{id}/left", serveLeft)
	adminRoute("POST /admin/bookings/{id}/note", serveBookingNote)
}

// markSeatedSQL seats a confirmed booking from two hours before its start until
// it ends, or a no_show that no fee was tried on (a late arrival): a fee row
// in any state but failed or expired blocks it, an unsettled one too, as that
// charge may have gone. The answer says whether the booking exists, whether
// this call moved it and whether it was seated already. $1 the booking id.
const markSeatedSQL = `WITH u AS (UPDATE tb_bookings b SET status = 'seated', seated_at = now(), no_show_at = NULL, updated_at = now()
   WHERE b.id = $1::bigint AND (
     (b.status = 'confirmed' AND now() >= b.starts_at - interval '2 hours' AND now() < b.ends_at)
     OR (b.status = 'no_show' AND NOT EXISTS (SELECT 1 FROM tb_payments x WHERE x.booking_id = b.id AND x.kind = 'fee'
       AND x.status NOT IN ('failed', 'expired')))) RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint), 'moved', (SELECT count(*) FROM u),
  'was', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint AND status = 'seated'))`

// markLeftSQL marks a seated booking as left and gives its table back from the
// next quarter hour on (never the first cell): the later claims go, the covers
// of those cells come off the counters, and the booking shrinks to the cells it
// kept, with the expected and taken counts in step so that
// tb_bookings_taken_chk still holds. Arrivals are unchanged: the first cell
// stays. The answer is that of markSeatedSQL, with was = left already.
// $1 the booking id.
const markLeftSQL = `WITH b AS (SELECT id, service_id, party, slots, ends_at, table_ids,
    GREATEST(to_timestamp((floor(extract(epoch FROM now()) / 900) + 1) * 900), slots[1] + interval '15 minutes') AS cut
  FROM tb_bookings WHERE id = $1::bigint AND status = 'seated' FOR UPDATE),
fr AS (DELETE FROM tb_table_claims c USING b WHERE c.booking_id = b.id AND c.slot_at >= b.cut RETURNING 1),
dec AS (SELECT b.service_id, x AS slot_at, b.party AS covers FROM b, unnest(b.slots) AS x WHERE x >= b.cut),
sc AS (UPDATE tb_slot_counts k SET covers = GREATEST(0, k.covers - dec.covers)
  FROM dec WHERE k.service_id = dec.service_id AND k.slot_at = dec.slot_at RETURNING 1),
u AS (UPDATE tb_bookings k SET status = 'left', left_at = now(), updated_at = now(), ends_at = LEAST(k.ends_at, b.cut),
    slots = ARRAY(SELECT x FROM unnest(b.slots) WITH ORDINALITY AS a(x, o) WHERE x < b.cut ORDER BY o),
    claims_expected = cardinality(b.table_ids) * (SELECT count(*) FROM unnest(b.slots) AS x WHERE x < b.cut),
    claims_taken = k.claims_taken - (SELECT count(*) FROM fr),
    counts_expected = (SELECT count(*) FROM unnest(b.slots) AS x WHERE x < b.cut),
    counts_taken = (SELECT count(*) FROM unnest(b.slots) AS x WHERE x < b.cut)
  FROM b WHERE k.id = b.id RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint), 'moved', (SELECT count(*) FROM u),
  'was', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint AND status = 'left'))`

// noteBookingSQL sets the staff note and, when asked, the sealed dietary note
// of a confirmed or seated booking that is not anonymised. $1 the booking id, $2 whether to set the
// staff note, $3 the staff note (” clears), $4 whether to set the dietary
// note, $5 the sealed note (null clears).
const noteBookingSQL = `WITH u AS (UPDATE tb_bookings SET updated_at = now(),
    staff_note = CASE WHEN $2::bool THEN NULLIF($3::text, '') ELSE staff_note END,
    diet_sealed = CASE WHEN $4::bool THEN $5::text ELSE diet_sealed END
  WHERE id = $1::bigint AND status IN ('confirmed', 'seated') AND anonymised_at IS NULL RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint), 'moved', (SELECT count(*) FROM u))`

// deskMove is the answer of a status statement.
type deskMove struct {
	Found bool  `json:"found"`
	Moved int64 `json:"moved"`
	Was   bool  `json:"was"`
}

// serveStatusMove runs a move statement and answers 404 for an unknown
// booking, 200 {status, moved} when the booking moved or already was there (a
// repeat changes nothing) and 409 for any other state.
func serveStatusMove(r sdk.HTTPRequest, sql, status, step string) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct{}
	if r.Body != "" && !decodeBody(r, &body) {
		return badRequest()
	}
	var m deskMove
	if err := dbJSON(sql, &m, id); err != nil {
		logStep(step, err)
		return unavailable()
	}
	switch {
	case !m.Found:
		return failReply(http.StatusNotFound, "not found")
	case m.Moved == 0 && !m.Was:
		return failReply(http.StatusConflict, feeNotAllowed)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": status, "moved": m.Moved > 0})
}

// serveSeated is POST /admin/bookings/{id}/seated.
func serveSeated(r sdk.HTTPRequest) sdk.HTTPResponse {
	return serveStatusMove(r, markSeatedSQL, "seated", "desk_seated")
}

// serveLeft is POST /admin/bookings/{id}/left.
func serveLeft(r sdk.HTTPRequest) sdk.HTTPResponse {
	return serveStatusMove(r, markLeftSQL, "left", "desk_left")
}

// serveBookingNote is POST /admin/bookings/{id}/note {"staff_note": text,
// "notes": text}: either key sets that note, "" clears it. The dietary note is
// sealed here and never read back by this route.
func serveBookingNote(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct {
		Staff *string `json:"staff_note"`
		Notes *string `json:"notes"`
	}
	if !decodeBody(r, &body) || (body.Staff == nil && body.Notes == nil) {
		return badRequest()
	}
	var staff, notes string
	if body.Staff != nil {
		staff = strings.TrimSpace(*body.Staff)
	}
	if body.Notes != nil {
		notes = strings.TrimSpace(*body.Notes)
	}
	if !validNote(staff, 300) || !validNote(notes, 500) {
		return badRequest()
	}
	var sealed any
	if notes != "" {
		s, err := seal(notes, "diet:"+strconv.FormatInt(id, 10))
		if err != nil || s == "" {
			logStep("desk_note_seal", err)
			return unavailable()
		}
		sealed = s
	}
	var m deskMove
	if err := dbJSON(noteBookingSQL, &m, id, body.Staff != nil, staff, body.Notes != nil, sealed); err != nil {
		logStep("desk_note", err)
		return unavailable()
	}
	switch {
	case !m.Found:
		return failReply(http.StatusNotFound, "not found")
	case m.Moved == 0:
		return failReply(http.StatusConflict, feeNotAllowed)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
