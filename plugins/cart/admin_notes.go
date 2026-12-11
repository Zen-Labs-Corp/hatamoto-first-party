package main

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Staff notes and tags of an order. A note is a timeline event of kind note;
// it is read by the owner screens only, never by a buyer mail or the order page.

const (
	maxNoteChars = 1000
	maxTags      = 10
)

// sqlAddNote writes a note on an order that has a number. $1 order id, $2 time,
// $3 who wrote it, $4 the text.
const sqlAddNote = `WITH ev AS (
  INSERT INTO order_events (order_id, at, actor, kind, text)
  SELECT id, $2::timestamptz, $3::text, 'note', $4::text FROM orders WHERE id = $1 AND number IS NOT NULL RETURNING 1
) SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM ev))`

// sqlSetTags replaces the tags of an order. $1 order id, $2 the JSON list.
const sqlSetTags = `WITH u AS (UPDATE orders SET tags = $2::jsonb WHERE id = $1 RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u))`

// serveNote answers POST /admin/orders/{id}/note {"text"}.
func serveNote(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		Text string `json:"text"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(400, msg)
	}
	text := strings.TrimSpace(body.Text)
	n := utf8.RuneCountInString(text)
	if n < 1 || n > maxNoteChars || strings.IndexFunc(text, func(c rune) bool { return unicode.IsControl(c) && c != '\n' }) >= 0 {
		return failReply(400, "A note is 1 to 1000 characters.")
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	var res struct {
		Done bool `json:"done"`
	}
	if err := dbJSON(sqlAddNote, &res, id, stamp(now()), r.User.ID, text); err != nil {
		return unavailable()
	}
	if !res.Done {
		return failReply(404, "not found")
	}
	return jsonReply(200, map[string]any{"ok": true})
}

// cleanTags trims the tags, drops repeats (ignoring case) and reports whether
// they fit: at most 10, each 1 to 30 characters with no control character.
func cleanTags(in []string) ([]string, bool) {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		n := utf8.RuneCountInString(t)
		if n < 1 || n > maxTagChars || strings.IndexFunc(t, unicode.IsControl) >= 0 {
			return nil, false
		}
		if k := strings.ToLower(t); !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	return out, len(out) <= maxTags
}

// serveTags answers POST /admin/orders/{id}/tags {"tags":[..]}: the list
// replaces the order's tags.
func serveTags(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body struct {
		Tags *[]string `json:"tags"`
	}
	if msg := decodeBody(r, &body); msg != "" || body.Tags == nil {
		return failReply(400, "bad request")
	}
	tags, ok := cleanTags(*body.Tags)
	if !ok {
		return failReply(400, "Use up to 10 tags of 1 to 30 characters each.")
	}
	id, idOK := pathID(r)
	if !idOK {
		return failReply(404, "not found")
	}
	list, err := json.Marshal(tags)
	if err != nil {
		return unavailable()
	}
	var res struct {
		Done bool `json:"done"`
	}
	if err := dbJSON(sqlSetTags, &res, id, string(list)); err != nil {
		return unavailable()
	}
	if !res.Done {
		return failReply(404, "not found")
	}
	return jsonReply(200, map[string]any{"ok": true, "tags": tags})
}
