package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// attendeesPerPage is the page size of the attendee list.
const attendeesPerPage = 100

// maxResends and resendGap are the resend guard: at most 5 per order, one per
// 10 minutes (kept in the statement that records the resend).
const (
	maxResends = 5
	resendGap  = "10 minutes"
)

// parseID reads the id of a path: digits only, above zero.
func parseID(raw string) (int64, bool) {
	if !idDigitsRe.MatchString(raw) {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0
}

// serveAttendees answers GET /admin/events/{id}/attendees?page=: tickets with
// their buyer, and the waitlist, 100 of each per page. Anonymised buyers show
// as "(removed)".
func serveAttendees(u *sdk.HTTPUser, eventID string, query map[string][]string) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	if !idOK(eventID) {
		return failReply(http.StatusBadRequest, "bad id")
	}
	page, err := strconv.Atoi(queryValue(query["page"]))
	if err != nil || page < 1 || page > 100000 {
		page = 1
	}
	offset := (page - 1) * attendeesPerPage
	slot, ok := slotFilter(query)
	if !ok {
		return failReply(http.StatusBadRequest, "bad time")
	}
	attendees, waiting := []json.RawMessage{}, []json.RawMessage{}
	err = dbJSON(`SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.id), '[]'::jsonb) FROM (
SELECT a.id, a.order_id, CASE WHEN o.anonymised_at IS NULL THEN o.name ELSE '(removed)' END AS name, o.email,
  `+ticketNameSQL+` AS type_name, a.status, a.created_at, o.mailed_at, o.answers, a.slot_id
FROM attendees a JOIN orders o ON o.id = a.order_id JOIN ticket_types t ON t.id = a.type_id
WHERE a.event_id = $1 AND ($4::bigint = 0 OR a.slot_id = $4) ORDER BY a.id LIMIT $2 OFFSET $3) x`, &attendees, eventID, attendeesPerPage+1, offset, slot)
	if err != nil {
		return unavailable()
	}
	if slot == 0 { // the waitlist is per ticket type, not per time
		err = dbJSON(`SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.id), '[]'::jsonb) FROM (
SELECT w.id, w.name, w.email, t.name AS type_name, w.status, w.created_at
FROM waitlist w JOIN ticket_types t ON t.id = w.type_id
WHERE w.event_id = $1 ORDER BY w.id LIMIT $2 OFFSET $3) x`, &waiting, eventID, attendeesPerPage+1, offset)
		if err != nil {
			return unavailable()
		}
	}
	times, err := entryTimes(eventID, `EXISTS (SELECT 1 FROM attendees a WHERE a.slot_id = s.id)`, "s.starts_at DESC", 200)
	if err != nil {
		return unavailable()
	}
	more := len(attendees) > attendeesPerPage || len(waiting) > attendeesPerPage
	attendees = attendees[:min(len(attendees), attendeesPerPage)]
	waiting = waiting[:min(len(waiting), attendeesPerPage)]
	return jsonReply(http.StatusOK, map[string]any{
		"attendees": attendees, "waitlist": waiting, "page": page, "has_more": more, "times": times,
	})
}

// slotFilter reads the slot query of the guest lists: a time id, 0 for every
// time when it is absent or empty. A value that is not an id is ok = false,
// so the caller refuses it rather than listing every time.
func slotFilter(query map[string][]string) (id int64, ok bool) {
	raw := queryValue(query["slot"])
	if raw == "" {
		return 0, true
	}
	return parseID(raw)
}

// entryTimes lists the times of an entry for a select: id and label in the
// time's zone (UTC when none is known). cond narrows s (slots), order and
// limit pick which. A plain event has none.
func entryTimes(eventID, cond, order string, limit int) ([]map[string]any, error) {
	var rows []struct {
		ID     int64     `json:"id"`
		Starts time.Time `json:"starts_at"`
		TZ     string    `json:"tz"`
	}
	err := dbJSON(`SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.n), '[]'::jsonb) FROM (
SELECT s.id, s.starts_at, coalesce(sc.time_zone, '') AS tz, row_number() OVER (ORDER BY `+order+`) AS n
FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
WHERE s.entity_id = $1 AND `+cond+` ORDER BY `+order+` LIMIT $2) x`, &rows, eventID, limit)
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{"id": r.ID, "label": timeLabel(r.Starts, zoneOrUTC(r.TZ))})
	}
	return out, err
}

// zoneOrUTC loads a zone by name; an empty or unknown name is UTC.
func zoneOrUTC(name string) *time.Location {
	if loc, err := time.LoadLocation(name); err == nil && name != "" {
		return loc
	}
	return time.UTC
}

// serveResend answers POST /admin/attendees/{id}/resend: the confirmation mail
// of the attendee's order again. One statement checks and records the resend,
// so two clicks cannot both pass the guard.
func serveResend(u *sdk.HTTPUser, rawID string) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	id, ok := parseID(rawID)
	if !ok {
		return failReply(http.StatusBadRequest, "bad id")
	}
	var orderID *int64
	err := dbJSON(`WITH u AS (UPDATE orders SET resent_at = now(), resend_count = resend_count + 1
    WHERE id = (SELECT order_id FROM attendees WHERE id = $1) AND anonymised_at IS NULL
      AND resend_count < $2 AND (resent_at IS NULL OR resent_at < now() - interval '`+resendGap+`') RETURNING id)
SELECT coalesce((SELECT to_jsonb(id) FROM u), 'null'::jsonb)`, &orderID, id, maxResends)
	if err != nil {
		return unavailable()
	}
	if orderID == nil {
		return failReply(http.StatusTooManyRequests, "resent recently; try again in a few minutes")
	}
	queued := false
	if _, err := deliver(kindConfirm, *orderID); err != nil {
		queued = enqueue(kindConfirm, *orderID) == nil
		if !queued {
			return unavailable()
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "queued": queued})
}

// serveCancel answers POST /admin/attendees/{id}/cancel: frees the seat and
// offers it to the waitlist. The attendee gets no email.
func serveCancel(u *sdk.HTTPUser, rawID string) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	id, ok := parseID(rawID)
	if !ok {
		return failReply(http.StatusBadRequest, "bad id")
	}
	_, promoted, ok := cancelAttendee(id)
	if !ok {
		return failReply(http.StatusConflict, "not an active ticket")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "promoted": promoted})
}
