package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

const (
	maxNoteRunes = 500
	maxNoteForm  = 8 << 10 // 500 runes of any script, form-encoded
)

// sqlNoteSave stores or replaces a visitor's note on a file. $1 gallery id, $2
// visitor id, $3 media id, $4 today, $5 body (1 to 500 characters). It writes
// nothing when the picks are shut, the file is not in the gallery or the
// visitor is not of the gallery.
const sqlNoteSave = `WITH ` + sqlOpenGallery + `
INSERT INTO cg_notes (gallery_id, visitor_id, media_id, body)
SELECT g.id, v.id, $3::text, $5::text FROM g JOIN cg_visitors v ON v.id = $2::bigint AND v.gallery_id = g.id
WHERE ` + sqlFileInGallery + `
ON CONFLICT (visitor_id, media_id) DO UPDATE SET body = EXCLUDED.body, updated_at = now()`

// sqlNoteDelete removes a visitor's note on a file while the picks are open.
// $1 gallery id, $2 visitor id, $3 media id, $4 today.
const sqlNoteDelete = `WITH ` + sqlOpenGallery + `
DELETE FROM cg_notes WHERE gallery_id = $1::bigint AND visitor_id = $2::bigint AND media_id = $3::text
AND EXISTS (SELECT 1 FROM g)`

// serveNote answers POST /note/{code}: it saves the visitor's note on a file,
// an empty note deletes it, and it always redirects back. A note over 500
// characters is refused, not cut.
func serveNote(r sdk.HTTPRequest) sdk.HTTPResponse {
	code := r.PathValues["code"]
	if !codeShape.MatchString(code) {
		return plain(http.StatusNotFound, "not found")
	}
	form, status := parseFormLimit(r, maxNoteForm)
	if status != 0 {
		return plain(status, "bad request")
	}
	id := form.Get("file")
	body, ok := cleanText(form.Get("note"), maxNoteRunes)
	if !validFileID(id) {
		return see303("/g/"+code, nil)
	}
	if !ok {
		return backTo(code, form, id)
	}
	p, refusal := resolvePicker(r, code)
	if refusal == refuseMissing {
		return plain(http.StatusNotFound, "not found")
	}
	if refusal != "" {
		return backTo(code, form, id)
	}
	if body == "" {
		_ = dbExec(sqlNoteDelete, p.Gallery, p.Visitor, id, today())
	} else {
		_ = dbExec(sqlNoteSave, p.Gallery, p.Visitor, id, today(), body)
	}
	return p.reply(backTo(code, form, id))
}
