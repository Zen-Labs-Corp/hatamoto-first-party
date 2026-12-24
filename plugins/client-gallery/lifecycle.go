package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

const (
	extendDays = 30 // days an extend, or a reopen without a date, adds
	maxYears   = 5  // the furthest closing date an owner may type
	dayLayout  = "2006-01-02"
)

// dateInput is the extend and reopen body; an empty date means the default.
type dateInput struct {
	ClosesOn string `json:"closes_on"`
}

// sqlLifeGallery reads the closing state. $1 id, $2 today (UTC). One row: the
// state as JSON, or null. closed follows the list rule: closed_at set or the
// closing date past.
const sqlLifeGallery = `SELECT (SELECT jsonb_build_object('closes_on', to_char(g.closes_on, 'YYYY-MM-DD'),
  'closed', g.closed_at IS NOT NULL OR (g.closes_on IS NOT NULL AND g.closes_on < $2::date),
  'closed_at', to_char(g.closed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))
FROM cg_galleries g WHERE g.id = $1::bigint)`

// sqlExtend moves the closing date and the end of the live visitor sessions.
// $1 id, $2 new closes_on, $3 new session end (RFC 3339); a session never lives
// past 30 days from its start.
const sqlExtend = `WITH g AS (UPDATE cg_galleries SET closes_on = $2::date, updated_at = now() WHERE id = $1::bigint RETURNING id)
UPDATE cg_sessions s SET expires_at = LEAST(s.created_at + interval '30 days', $3::timestamptz)
FROM g WHERE s.gallery_id = g.id AND NOT s.preview`

// sqlClose closes a gallery now and ends every session of it, previews included. $1 id.
const sqlClose = `WITH c AS (UPDATE cg_galleries SET closed_at = now(), updated_at = now() WHERE id = $1::bigint AND closed_at IS NULL RETURNING id)
DELETE FROM cg_sessions WHERE gallery_id = $1::bigint`

// sqlLifeReopen opens a gallery again with a new closing date and forgets its
// reminder log rows so the next round sends again. $1 id, $2 closes_on.
const sqlLifeReopen = `WITH g AS (UPDATE cg_galleries SET closed_at = NULL, closes_on = $2::date, updated_at = now() WHERE id = $1::bigint RETURNING id)
DELETE FROM cg_mail_log WHERE gallery_id = $1::bigint AND kind = 'reminder'`

// lifeGallery is the row sqlLifeGallery answers.
type lifeGallery struct {
	ClosesOn *string `json:"closes_on"`
	Closed   bool    `json:"closed"`
}

// typedDate checks an owner-typed closing date: a real day after today and at most five years ahead.
func typedDate(v string, today time.Time) (string, bool) {
	d, err := time.Parse(dayLayout, v)
	if err != nil || !d.After(today) || d.After(today.AddDate(maxYears, 0, 0)) {
		return "", false
	}
	return v, true
}

// lifeLoad is the start of each route: the user, the id, the body (when in is
// not nil) and the gallery state. A non-zero response is the answer.
func lifeLoad(r sdk.HTTPRequest, in *dateInput) (int64, *lifeGallery, time.Time, *sdk.HTTPResponse) {
	fail := func(res sdk.HTTPResponse) (int64, *lifeGallery, time.Time, *sdk.HTTPResponse) {
		return 0, nil, time.Time{}, &res
	}
	if r.User == nil {
		return fail(forbidden())
	}
	id, ok := pathID(r)
	if !ok {
		return fail(notFound())
	}
	if in != nil {
		if msg := decodeBody(r, in); msg != "" {
			return fail(badRequest(msg))
		}
	}
	day := today()
	var g *lifeGallery
	if err := dbJSON(sqlLifeGallery, &g, id, day); err != nil {
		return fail(unavailable())
	}
	if g == nil {
		return fail(notFound())
	}
	t, _ := time.Parse(dayLayout, day)
	return id, g, t, nil
}

// lifeReply is the answer of all three routes.
func lifeReply(closesOn *string, closed bool) sdk.HTTPResponse {
	status := "open"
	if closed {
		status = "closed"
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "closes_on": closesOn, "status": status})
}

// serveExtend answers POST /admin/galleries/{id}/extend: a later closing date,
// by default 30 days past the current one (or today), and live sessions follow it.
func serveExtend(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in dateInput
	id, g, day, res := lifeLoad(r, &in)
	if res != nil {
		return *res
	}
	if g.Closed {
		return failReply(http.StatusConflict, "This gallery is closed. Reopen it instead.")
	}
	date := in.ClosesOn
	switch {
	case date != "":
		var ok bool
		if date, ok = typedDate(date, day); !ok {
			return unprocessable("Type a date after today and within five years.")
		}
	case g.ClosesOn == nil:
		return unprocessable("This gallery never closes. Type a date.")
	default:
		from, err := time.Parse(dayLayout, *g.ClosesOn)
		if err != nil {
			return unavailable()
		}
		if from.Before(day) {
			from = day
		}
		date = from.AddDate(0, 0, extendDays).Format(dayLayout)
	}
	end, _ := time.Parse(dayLayout, date)
	if err := dbExec(sqlExtend, id, date, end.Add(24*time.Hour).Format(time.RFC3339)); err != nil {
		return unavailable()
	}
	return lifeReply(&date, false)
}

// serveClose answers POST /admin/galleries/{id}/close: the gallery closes now
// and its sessions end. It does nothing when the gallery is already closed.
func serveClose(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, g, _, res := lifeLoad(r, nil)
	if res != nil {
		return *res
	}
	if err := dbExec(sqlClose, id); err != nil {
		return unavailable()
	}
	return lifeReply(g.ClosesOn, true)
}

// serveReopenGallery answers POST /admin/galleries/{id}/reopen: a closed
// gallery opens with a new closing date, by default 30 days from today.
func serveReopenGallery(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in dateInput
	id, g, day, res := lifeLoad(r, &in)
	if res != nil {
		return *res
	}
	if !g.Closed {
		return failReply(http.StatusConflict, "This gallery is open.")
	}
	date := day.AddDate(0, 0, extendDays).Format(dayLayout)
	if in.ClosesOn != "" {
		var ok bool
		if date, ok = typedDate(in.ClosesOn, day); !ok {
			return unprocessable("Type a date after today and within five years.")
		}
	}
	if err := dbExec(sqlLifeReopen, id, date); err != nil {
		return unavailable()
	}
	return lifeReply(&date, false)
}
