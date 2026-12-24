package main

import (
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

const (
	maxMessageRunes = 2000
	maxSendForm     = 24 << 10 // 2000 runes of any script, form-encoded
)

// sqlSend sends a visitor's list once. $1 gallery id, $2 visitor id, $3
// message, $4 today. One statement: shutting the picks and recording the send
// go together, so two posts at once send once (the second finds the picks
// shut). It sends nothing for a closed gallery, a list that does not count
// (guest of a client-list gallery) or an empty list. The answer is the send id,
// or null when nothing was sent. pick_count is set by sqlSentList once the
// list can no longer change.
const sqlSend = `WITH upd AS (UPDATE cg_galleries g SET picks_open = false
    FROM cg_visitors v WHERE g.id = $1::bigint AND v.id = $2::bigint AND v.gallery_id = g.id
    AND g.picks_open AND g.closed_at IS NULL AND (g.closes_on IS NULL OR g.closes_on >= $4::date)
    AND ` + sqlCounts + ` AND EXISTS (SELECT 1 FROM cg_picks p JOIN cg_files f ON f.gallery_id = p.gallery_id AND f.media_id = p.media_id WHERE p.visitor_id = v.id)
    RETURNING g.id),
  s AS (INSERT INTO cg_sends (gallery_id, visitor_id, pick_count, message)
    SELECT id, $2::bigint, 0, $3::text FROM upd RETURNING id)
SELECT to_jsonb((SELECT id FROM s))`

// sqlSentList fixes the size of a send and reads what the mails need. $1 send
// id. It runs after sqlSend, in a fresh snapshot: the picks are shut by then.
var sqlSentList = `WITH s AS (UPDATE cg_sends x SET pick_count = (SELECT count(*) FROM cg_picks p JOIN cg_files f ON f.gallery_id = p.gallery_id AND f.media_id = p.media_id WHERE p.visitor_id = x.visitor_id)
    WHERE x.id = $1::bigint RETURNING x.id, x.gallery_id, x.visitor_id, x.pick_count, x.message, x.sent_at)
SELECT jsonb_build_object('gallery', s.gallery_id, 'visitor', s.visitor_id,
  'title', g.title, 'client_name', g.client_name, 'client_email', g.client_email, 'visitor_email', v.email,
  'sent_at', to_char(s.sent_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
  'message', s.message, 'count', s.pick_count,
  ` + listParts("s.visitor_id") + `)
FROM s JOIN cg_galleries g ON g.id = s.gallery_id JOIN cg_visitors v ON v.id = s.visitor_id`

// listParts is the "rows" and "notes" members of a list document: the picked
// files of the visitor expression with their notes, and the visitor's notes,
// both in set and file order.
func listParts(visitor string) string {
	return `  'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('name', f.filename, 'set', st.label, 'note', COALESCE(n.body, ''))
      ORDER BY st.position, f.pos)
    FROM cg_picks p JOIN cg_files f ON f.gallery_id = p.gallery_id AND f.media_id = p.media_id
    JOIN cg_sets st ON st.id = f.set_id
    LEFT JOIN cg_notes n ON n.visitor_id = p.visitor_id AND n.media_id = p.media_id
    WHERE p.visitor_id = ` + visitor + `), '[]'::jsonb),
  'notes', COALESCE((SELECT jsonb_agg(jsonb_build_object('name', f.filename, 'body', n.body) ORDER BY st.position, f.pos)
    FROM cg_notes n JOIN cg_files f ON f.gallery_id = n.gallery_id AND f.media_id = n.media_id
    JOIN cg_sets st ON st.id = f.set_id
    WHERE n.visitor_id = ` + visitor + `), '[]'::jsonb)`
}

// sentList is what one send holds, as sqlSentList answers it.
type sentList struct {
	Gallery      int64     `json:"gallery"`
	Visitor      int64     `json:"visitor"`
	Title        string    `json:"title"`
	ClientName   string    `json:"client_name"`
	ClientEmail  string    `json:"client_email"`
	VisitorEmail *string   `json:"visitor_email"`
	SentAt       string    `json:"sent_at"`
	Message      string    `json:"message"`
	Count        int       `json:"count"`
	Rows         []pickRow `json:"rows"`
	Notes        []noteRow `json:"notes"`
}

// noteRow is a visitor's note with the name of its file.
type noteRow struct {
	Name string `json:"name"`
	Body string `json:"body"`
}

// sendPicks sends the list of p once. It answers nil when nothing was sent:
// the picks are shut, the list is empty, or it is not the list that counts.
func sendPicks(p picker, message string) (*sentList, error) {
	var id *int64
	if err := dbJSON(sqlSend, &id, p.Gallery, p.Visitor, message, today()); err != nil || id == nil {
		return nil, err
	}
	var list sentList
	if err := dbJSON(sqlSentList, &list, *id); err != nil {
		return nil, err
	}
	return &list, nil
}

// serveSend answers POST /send/{code}: the visitor's list is sent once with an
// optional message, and the post always redirects to the send view, which shows
// from the stored state what happened. A message over 2000 characters is
// refused, not cut.
func serveSend(r sdk.HTTPRequest) sdk.HTTPResponse {
	code := r.PathValues["code"]
	if !codeShape.MatchString(code) {
		return plain(http.StatusNotFound, "not found")
	}
	form, status := parseFormLimit(r, maxSendForm)
	if status != 0 {
		return plain(status, "bad request")
	}
	back := see303("/g/"+code, url.Values{"view": {"send"}})
	message, ok := cleanText(form.Get("message"), maxMessageRunes)
	if !ok {
		return back
	}
	p, refusal := resolvePicker(r, code)
	if refusal == refuseMissing {
		return plain(http.StatusNotFound, "not found")
	}
	if refusal != "" {
		return back
	}
	if list, err := sendPicks(p, message); err == nil && list != nil {
		sendPicksMails(*list)
	}
	return p.reply(back)
}
