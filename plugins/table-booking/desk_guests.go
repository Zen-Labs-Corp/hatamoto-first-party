package main

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/guests", serveGuestSearch)
	adminRoute("GET /admin/guests/{id}", serveGuestDetail)
	adminRoute("POST /admin/guests/{id}/note", serveGuestNote)
}

const (
	guestQueryMin = 2
	guestQueryMax = 80
	guestNoteMax  = 500
	guestRows     = 50
)

// guestSearchSQL ($1 the escaped search text, "" for none; $2 the time zone)
// finds guests by the start of the email or a part of the name, newest first.
// The sealed note never leaves it: only whether there is one.
const guestSearchSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'name', COALESCE(x.name, ''), 'email', x.email,
  'phone', COALESCE(x.phone, ''), 'visits', x.visits, 'no_shows', x.no_shows, 'last_visit', x.last_visit,
  'has_note', x.has_note, 'news_opt_in', x.news_opt_in) ORDER BY x.updated_at DESC, x.id DESC), '[]'::jsonb)
FROM (SELECT g.id, g.name, g.email, g.phone, g.updated_at, g.news_opt_in, g.note_sealed IS NOT NULL AS has_note,
    (SELECT count(*) FROM tb_bookings b WHERE b.guest_id = g.id
      AND (b.status IN ('seated', 'left') OR (b.status = 'confirmed' AND b.ends_at < now()))) AS visits,
    (SELECT count(*) FROM tb_bookings b WHERE b.guest_id = g.id AND b.status = 'no_show') AS no_shows,
    COALESCE((SELECT to_char(max(b.starts_at) AT TIME ZONE $2::text, 'YYYY-MM-DD') FROM tb_bookings b
      WHERE b.guest_id = g.id AND b.status IN ('seated', 'left', 'confirmed') AND b.starts_at < now()), '') AS last_visit
  FROM tb_guests g
  WHERE $1::text = '' OR g.email LIKE lower($1::text) || '%' ESCAPE '\' OR lower(g.name) LIKE '%' || lower($1::text) || '%' ESCAPE '\'
  ORDER BY g.updated_at DESC, g.id DESC LIMIT 50) x`

// guestDetailSQL ($1 the guest id, $2 the time zone) answers the guest with
// the sealed note (opened in Go) and the last 50 bookings; guest is null when
// there is none.
const guestDetailSQL = `SELECT jsonb_build_object('guest', (SELECT jsonb_build_object('id', g.id, 'name', COALESCE(g.name, ''),
    'email', g.email, 'phone', COALESCE(g.phone, ''), 'news_opt_in', g.news_opt_in,
    'news_consent_at', COALESCE(to_char(g.news_consent_at AT TIME ZONE $2::text, 'YYYY-MM-DD'), ''),
    'news_consent_text', COALESCE(g.news_consent_text, ''), 'note_sealed', g.note_sealed,
    'visits', (SELECT count(*) FROM tb_bookings b WHERE b.guest_id = g.id
      AND (b.status IN ('seated', 'left') OR (b.status = 'confirmed' AND b.ends_at < now()))),
    'no_shows', (SELECT count(*) FROM tb_bookings b WHERE b.guest_id = g.id AND b.status = 'no_show'))
  FROM tb_guests g WHERE g.id = $1::bigint),
  'bookings', COALESCE((SELECT jsonb_agg(jsonb_build_object('ref', COALESCE(h.ref, ''),
    'date', to_char(h.starts_at AT TIME ZONE $2::text, 'YYYY-MM-DD'), 'time', to_char(h.starts_at AT TIME ZONE $2::text, 'HH24:MI'),
    'party', h.party, 'status', h.status, 'source', h.source) ORDER BY h.starts_at DESC, h.id DESC)
    FROM (SELECT * FROM tb_bookings b WHERE b.guest_id = $1::bigint ORDER BY b.starts_at DESC, b.id DESC LIMIT 50) h), '[]'::jsonb))`

// guestNoteSQL ($1 the guest id, $2 the sealed note, NULL to clear it).
const guestNoteSQL = `WITH u AS (UPDATE tb_guests SET note_sealed = $2::text, updated_at = now() WHERE id = $1::bigint RETURNING 1)
SELECT jsonb_build_object('updated', (SELECT count(*) FROM u))`

// likeEscape escapes % _ and \ so the text matches literally.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// serveGuestSearch is GET /admin/guests?q=: up to 50 guests.
func serveGuestSearch(r sdk.HTTPRequest) sdk.HTTPResponse {
	q := ""
	if v := r.Query["q"]; len(v) > 0 {
		q = strings.TrimSpace(v[0])
	}
	if n := utf8.RuneCountInString(q); q != "" && (n < guestQueryMin || n > guestQueryMax) {
		return badRequest()
	}
	s, err := readEngineSettings()
	if err != nil {
		logStep("guests", err)
		return unavailable()
	}
	rows := []map[string]any{}
	if err := dbJSON(guestSearchSQL, &rows, likeEscape(q), s.Loc.String()); err != nil {
		logStep("guests", err)
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "guests": rows})
}

// serveGuestDetail is GET /admin/guests/{id}. A note that cannot be opened
// shows note_error and no text.
func serveGuestDetail(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	s, err := readEngineSettings()
	if err != nil {
		logStep("guest", err)
		return unavailable()
	}
	var doc struct {
		Guest    map[string]any   `json:"guest"`
		Bookings []map[string]any `json:"bookings"`
	}
	if err := dbJSON(guestDetailSQL, &doc, id, s.Loc.String()); err != nil {
		logStep("guest", err)
		return unavailable()
	}
	if doc.Guest == nil {
		return notFound()
	}
	if sealed, _ := doc.Guest["note_sealed"].(string); sealed != "" {
		if plain, ok := open(sealed, "guest:"+strconv.FormatInt(id, 10)); ok {
			doc.Guest["note"] = plain
		} else {
			doc.Guest["note_error"] = true
			logStep("guest_note", nil)
		}
	}
	delete(doc.Guest, "note_sealed")
	if doc.Bookings == nil {
		doc.Bookings = []map[string]any{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "guest": doc.Guest, "bookings": doc.Bookings})
}

// serveGuestNote is POST /admin/guests/{id}/note {"note"}: the note is sealed
// for the guest; "" clears it. When sealing fails nothing is kept.
func serveGuestNote(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var in struct {
		Note string `json:"note"`
	}
	if !ok || !decodeBody(r, &in) {
		return badRequest()
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > guestNoteMax {
		return badRequest()
	}
	var sealed any
	if note != "" {
		v, err := seal(note, "guest:"+strconv.FormatInt(id, 10))
		if err != nil {
			logStep("guest_seal", err)
			return unavailable()
		}
		sealed = v
	}
	var out struct {
		Updated int `json:"updated"`
	}
	if err := dbJSON(guestNoteSQL, &out, id, sealed); err != nil {
		logStep("guest_note", err)
		return unavailable()
	}
	if out.Updated == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
